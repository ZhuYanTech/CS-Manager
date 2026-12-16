//go:build darwin

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// These are the reviewed, fingerprint-pinned builder and runtime sources.
//
//go:embed resources/csescape-runtime/csescape/__init__.py resources/csescape-runtime/csescape/api.py resources/csescape-runtime/csescape/bundle.py resources/csescape-runtime/csescape/cli.py resources/csescape-runtime/csescape/native.py resources/csescape-runtime/csescape/patches.py resources/csescape-runtime/csescape/patches_0176.py resources/csescape-runtime/csescape/smoke.py
//go:embed resources/csescape-runtime/csescape/*.cjs resources/csescape-runtime/csescape/release-session-stop.py
//go:embed resources/csescape-runtime/csescape/folder-picker.js
var escapeSource embed.FS

const escapeWorkspaceDir = "escape-workspace"
const escapePinnedVersion = "0.1.76"
const escapePinnedCDHash = "14bcf43a0bcd02409837a8b84cf6bd74b3e48b21"
const escapePinnedCLIHash = "a19b46594710cb3d00192d3a66100d546f6e8d8638675d7b77001f94118494e2"
const escapePinnedASARHash = "247a181000f4d10f265c279b1625dc7b0197027684a5cd4691f556491374ae1f"

// Recognize old Manager receipts solely for status, shutdown and replacement.
var legacyEscapeSource = appIdentity{Version: "0.1.75", CDHash: "4577e006d913fd7853a77fae688d4dcdd5f535b3", Official: true}

const escapeHomeMarker = "CS Manager isolated Escape data\n"
const escapeModelPattern = `^[!-~]{1,256}$`

var (
	escapeModelID       = regexp.MustCompile(escapeModelPattern)
	escapeCDHashPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	escapeSHA256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	escapeSupportDir    = defaultEscapeSupportDir
	escapeInstalledPath = installedPath
)

type escapeLayout struct {
	support, root, home, builds string
}

// Older verified app bundles can be stopped and replaced. New builds carry only the CLI and web resources.
const escapeBundleRevision = 4 // First CLI-only .bundle, still valid for stopping and migration.
const escapeRuntimeRevision = 6
const workspaceBundleName = "Claude Science Runtime.bundle"
const workspaceBundleID = "com.cretu.csmanager.science-runtime"

type escapeBuildReceipt struct {
	Runtime   int         `json:"runtime_revision,omitempty"`
	Schema    int         `json:"schema"`
	Base      string      `json:"base"`
	Model     string      `json:"model"`
	Source    appIdentity `json:"source"`
	Candidate appIdentity `json:"candidate"`
	CLI       string      `json:"cli"`
	ASAR      string      `json:"asar,omitempty"`
}

type escapeBuildResult struct {
	Status string `json:"status"`
	Output string `json:"output"`
	Bundle struct {
		CDHash string `json:"cdhash"`
		CLI    string `json:"cli"`
	} `json:"bundle"`
	Validation map[string]any `json:"validation"`
}

func defaultEscapeSupportDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("无法定位 macOS 用户目录")
	}
	return filepath.Join(home, "Library", "Application Support", "CS Manager"), nil
}

func escapeLayoutForUser() (escapeLayout, error) {
	support, err := escapeSupportDir()
	if err != nil {
		return escapeLayout{}, err
	}
	root := filepath.Join(support, escapeWorkspaceDir)
	return escapeLayout{support: support, root: root, home: filepath.Join(root, "home"), builds: filepath.Join(root, "builds")}, nil
}

func ensureOwnedParent(path string) error {
	path = filepath.Clean(path)
	var missing []string
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, current)
		} else if err != nil {
			return err
		} else {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("CS Manager 支持目录类型异常")
			}
			resolved, resolveErr := filepath.EvalSymlinks(current)
			if resolveErr != nil || resolved != current {
				return errors.New("CS Manager 支持目录路径异常")
			}
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		mode := os.FileMode(0755)
		if missing[i] == path {
			mode = 0700
		}
		if err := os.Mkdir(missing[i], mode); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("CS Manager 支持目录类型异常")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	resolved, resolveErr := filepath.EvalSymlinks(path)
	if !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0077 != 0 || resolveErr != nil || resolved != path {
		return errors.New("CS Manager 支持目录所有者、权限或路径异常")
	}
	return nil
}

func ensurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("私有目录权限异常：%s", filepath.Base(path))
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("私有目录所有者异常：%s", filepath.Base(path))
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return fmt.Errorf("私有目录不能包含符号链接：%s", filepath.Base(path))
	}
	return nil
}

func ensureOwnedFile(path string, max int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || int(stat.Uid) != os.Getuid() || stat.Nlink != 1 || info.Size() > max {
		return nil, errors.New("私有文件类型、所有者或权限异常")
	}
	return io.ReadAll(io.LimitReader(file, max+1))
}

func ensureEscapeHome(layout escapeLayout) error {
	// Darwin's sockaddr_un.sun_path has room for 103 pathname bytes and NUL.
	if len(filepath.Join(layout.home, ".claude-science", "daemon.sock")) >= 104 {
		return errors.New("数据目录过长，无法创建 macOS 本机会话套接字")
	}
	if err := ensureOwnedParent(layout.support); err != nil {
		return err
	}
	if err := ensurePrivateDir(layout.support); err != nil {
		return err
	}
	for _, dir := range []string{layout.root, layout.home, layout.builds} {
		if err := ensurePrivateDir(dir); err != nil {
			return err
		}
	}
	marker := filepath.Join(layout.home, ".cs-manager-escape-home")
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err == nil {
		if _, err = f.WriteString(escapeHomeMarker); err != nil {
			f.Close()
			return err
		}
		if err = f.Sync(); err != nil {
			f.Close()
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	} else if b, readErr := ensureOwnedFile(marker, 128); readErr != nil || string(b) != escapeHomeMarker {
		return errors.New("工作区标记无效")
	}
	for _, name := range []string{"tmp", "config", "cache", "share", ".claude-science"} {
		if err := ensurePrivateDir(filepath.Join(layout.home, name)); err != nil {
			return err
		}
	}
	if err := checkManagerKeyFile(filepath.Join(layout.home, ".claude-science")); err != nil {
		return err
	}
	config := filepath.Join(layout.home, ".claude-science", "config.toml")
	if _, err := os.Lstat(config); errors.Is(err, os.ErrNotExist) {
		// Manager always starts the isolated CLI with --port 0 and --sandbox-port 0.
		// Keep a valid fallback in config without probing and releasing a port.
		body := "host = \"127.0.0.1\"\nport = 3425\n[conda]\nauto_install = false\n"
		if err := os.WriteFile(config, []byte(body), 0600); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		if _, err := ensureOwnedFile(config, 64<<10); err != nil {
			return err
		}
		if err := os.Chmod(config, 0600); err != nil {
			return err
		}
	}
	return nil
}

// Only inspect metadata here. The CLI owns key parsing and guards generation
// again at the point of use, including when a file is incomplete.
func checkManagerKeyFile(data string) error {
	info, err := os.Lstat(filepath.Join(data, "encryption.key"))
	if errors.Is(err, os.ErrNotExist) {
		if _, dbErr := os.Lstat(filepath.Join(data, "operon-cli.db")); errors.Is(dbErr, os.ErrNotExist) {
			return nil
		}
		return errors.New("本地数据库的 encryption.key 丢失，请从同一份备份恢复原密钥")
	}
	if err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if ok && info.Mode().IsRegular() && info.Size() > 0 && info.Mode().Perm()&0077 == 0 && int(stat.Uid) == os.Getuid() && stat.Nlink == 1 {
			return nil
		}
	}
	return errors.New("本地 encryption.key 文件异常，请检查原密钥及文件权限")
}

func escapePrefsPath(layout escapeLayout) string { return filepath.Join(layout.root, "settings.json") }

func loadEscapePrefs() escapePrefs {
	layout, err := escapeLayoutForUser()
	if err != nil || ensureOwnedParent(layout.support) != nil || ensurePrivateDir(layout.support) != nil || ensurePrivateDir(layout.root) != nil {
		return escapePrefs{Base: "http://127.0.0.1:3425"}
	}
	b, err := ensureOwnedFile(escapePrefsPath(layout), 4096)
	if err != nil {
		return escapePrefs{Base: "http://127.0.0.1:3425"}
	}
	var p escapePrefs
	if json.Unmarshal(b, &p) != nil || p.Base == "" {
		return escapePrefs{Base: "http://127.0.0.1:3425"}
	}
	return p
}

func saveEscapePrefs(layout escapeLayout, p escapePrefs) error {
	if err := ensureOwnedParent(layout.support); err != nil {
		return err
	}
	if err := ensurePrivateDir(layout.support); err != nil {
		return err
	}
	if err := ensurePrivateDir(layout.root); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil || len(b) > 4096 {
		return errors.New("设置无效")
	}
	return replaceEscapeSettings(escapePrefsPath(layout), b, 4096)
}

func replaceEscapeSettings(path string, b []byte, limit int64) error {
	if int64(len(b))+1 > limit {
		return errors.New("设置文件过大")
	}
	if _, err := ensureOwnedFile(path, limit); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("设置文件类型、所有者或权限异常")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(append(b, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if _, err := ensureOwnedFile(path, limit); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("设置文件在保存期间发生变化")
	}
	return os.Rename(temp, path)
}

// Bind an older workspace's saved model to the settings of its verified
// candidate. The selection should survive an upgrade with the same settings.
func bindLegacyEscapeModel(home string, receipt escapeBuildReceipt) error {
	const limit = 64 << 10
	path := filepath.Join(home, ".claude-science", "cs-local-model.json")
	b, err := ensureOwnedFile(path, limit)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var state map[string]json.RawMessage
	if err := json.Unmarshal(b, &state); err != nil || state == nil {
		return errors.New("工作区模型设置无效")
	}
	if _, hasModel := state["model"]; !hasModel || state["configuredModel"] != nil || state["configuredOrigin"] != nil {
		return nil
	}
	state["configuredModel"], _ = json.Marshal(receipt.Model)
	state["configuredOrigin"], _ = json.Marshal(receipt.Base)
	b, err = json.Marshal(state)
	if err != nil {
		return err
	}
	return replaceEscapeSettings(path, b, limit)
}

func canonicalEscapeBase(raw string) (string, error) {
	if raw == "" || raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, " %\\?#") {
		return "", errors.New("填写不含凭据的 HTTP 回环 API 地址")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/" && u.Path != "/v1" && u.Path != "/v1/") {
		return "", errors.New("仅支持 HTTP 回环地址，可选 /v1 路径")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if host != "127.0.0.1" && host != "::1" {
		return "", errors.New("仅支持 localhost、127.0.0.1 或 [::1]")
	}
	if host == "::1" {
		if !strings.HasPrefix(u.Host, "[") {
			return "", errors.New("IPv6 地址需要方括号")
		}
		host = "[::1]"
	}
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("API 端口无效")
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("API 端口无效")
		}
		port = strconv.Itoa(n)
	}
	if port == "" || port == "80" {
		return "http://" + host, nil
	}
	return "http://" + host + ":" + port, nil
}

func escapeRuntime() (string, error) {
	layout, err := escapeLayoutForUser()
	if err != nil {
		return "", err
	}
	if err := ensureOwnedParent(layout.support); err != nil {
		return "", err
	}
	if err := ensurePrivateDir(layout.support); err != nil {
		return "", err
	}
	if err := ensurePrivateDir(filepath.Join(layout.support, "escape-runtime")); err != nil {
		return "", err
	}
	root := "resources/csescape-runtime"
	h := sha256.New()
	var files []string
	err = fs.WalkDir(escapeSource, root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil || len(files) == 0 {
		return "", errors.New("运行组件缺失")
	}
	slices.Sort(files)
	for _, name := range files {
		data, err := escapeSource.ReadFile(name)
		if err != nil {
			return "", err
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
	}
	version := hex.EncodeToString(h.Sum(nil))
	parent := filepath.Join(layout.support, "escape-runtime")
	destination := filepath.Join(parent, version)
	if _, err := os.Lstat(destination); err == nil {
		if err := verifyEmbeddedRuntime(destination, root, files); err != nil {
			return "", err
		}
		return destination, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, ".runtime-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for _, name := range files {
		rel := strings.TrimPrefix(name, root+"/")
		target := filepath.Join(stage, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", err
		}
		data, err := escapeSource.ReadFile(name)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			return "", err
		}
	}
	if err := os.Rename(stage, destination); err != nil {
		if _, statErr := os.Lstat(destination); statErr == nil {
			if verifyErr := verifyEmbeddedRuntime(destination, root, files); verifyErr == nil {
				return destination, nil
			}
		}
		return "", err
	}
	return destination, nil
}

func verifyEmbeddedRuntime(dir, embeddedRoot string, files []string) error {
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	expectedPaths := make(map[string]bool, len(files))
	for _, name := range files {
		expectedPaths[strings.TrimPrefix(name, embeddedRoot+"/")] = true
	}
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if entry.IsDir() {
			return ensurePrivateDir(path)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || !expectedPaths[rel] {
			return errors.New("运行组件包含未授权文件")
		}
		return nil
	}); err != nil {
		return err
	}
	for _, name := range files {
		rel := strings.TrimPrefix(name, embeddedRoot+"/")
		actual, err := ensureOwnedFile(filepath.Join(dir, rel), 2<<20)
		expected, readErr := escapeSource.ReadFile(name)
		if err != nil || readErr != nil || !bytes.Equal(actual, expected) {
			return errors.New("运行组件校验失败")
		}
	}
	return nil
}

func escapeEnv(home string) []string {
	path := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	return []string{
		"HOME=" + home,
		"USER=" + fmt.Sprint(os.Getuid()),
		"LOGNAME=" + fmt.Sprint(os.Getuid()),
		"PATH=" + path,
		"LANG=en_US.UTF-8",
		"TMPDIR=" + filepath.Join(home, "tmp"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, "share"),
		"CS_MANAGER_HOME_ROOT=" + filepath.Dir(home),
		"OPERON_DISABLE_TELEMETRY=1",
		"OPERON_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"OPERON_DISABLE_WIRE_LIVENESS=1",
		"NO_COLOR=1",
	}
}

func limitedOutput(limit int) *boundedBuffer { return &boundedBuffer{limit: limit} }

type boundedBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.data.Len()
	if remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = b.data.Write(p)
	}
	return n, nil
}

// Only locally defined labels and HTTP status numbers may reach the UI.
func escapeBuilderFailure(output []byte) error {
	var envelope struct {
		Error struct {
			Stage      string `json:"stage"`
			Code       string `json:"code"`
			HTTPStatus int    `json:"http_status"`
		} `json:"error"`
	}
	if len(output) <= 1024 && json.Unmarshal(output, &envelope) == nil {
		d := envelope.Error
		stage := map[string]string{
			"setup": "构建器初始化", "source": "官方应用校验", "catalog": "本地模型目录",
			"selection": "模型选择", "messages": "Messages 流式探测", "build": "工作区副本构建",
			"smoke": "原生工作区隔离验证", "output": "构建产物写入",
		}[d.Stage]
		if stage != "" {
			if d.Code == "http" && d.HTTPStatus >= 100 && d.HTTPStatus <= 599 && (d.Stage == "messages" || d.Stage == "catalog") {
				return fmt.Errorf("工作区：%s收到 HTTP %d", stage, d.HTTPStatus)
			}
			detail := map[string]string{
				"connection": "连接中断或服务未监听，请检查回环服务", "timeout": "等待超时",
				"tool_limit":  "模型在工具调用轮耗尽了 1024 个输出 token（max_tokens）",
				"reply_limit": "模型在工具结果回复轮耗尽了 1024 个输出 token（max_tokens）",
				"tool_call":   "模型未完成要求的工具调用", "tool_input": "工具调用参数与探针要求不符",
				"tool_choice_ignored": "模型未按测试请求返回工具调用", "tool_block_missing": "服务未返回完整工具调用块",
				"reply": "工具结果未得到完整的流式文本回复", "refusal": "模型拒绝了测试请求",
				"not_sse": "服务未返回 text/event-stream", "stream_error": "服务返回了流式错误事件",
				"incomplete_stream": "流在 message_stop 前结束", "node_missing": "构建环境的 PATH 中找不到 node",
			}[d.Code]
			if d.Stage == "selection" && d.Code == "failed" {
				detail = "请重新获取模型目录并选择其中的模型 ID"
			}
			if detail != "" {
				return fmt.Errorf("工作区：%s失败：%s", stage, detail)
			}
			return fmt.Errorf("工作区：%s失败", stage)
		}
	}
	return errors.New("构建器退出，未返回可识别的阶段信息")
}

func runEscapeBuilder(ctx context.Context, runtimeDir, home string, args ...string) ([]byte, error) {
	python := "/usr/bin/python3"
	if _, err := os.Stat(python); err != nil {
		return nil, errors.New("需要 macOS 系统 Python 3")
	}
	code := "import sys; sys.path.insert(0, sys.argv.pop(1)); from csescape.cli import main; raise SystemExit(main(manager=True))"
	// Keep Python's import cache out of the hash-verified runtime directory.
	commandArgs := []string{"-I", "-B", "-c", code, runtimeDir}
	commandArgs = append(commandArgs, args...)
	cmd := exec.CommandContext(ctx, python, commandArgs...)
	cmd.Dir = home
	cmd.Env = escapeEnv(home)
	stdout := limitedOutput(1 << 20)
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("构建或验证超时：%w", ctx.Err())
		}
		return nil, escapeBuilderFailure(stdout.data.Bytes())
	}
	return bytes.Clone(stdout.data.Bytes()), nil
}

func escapeCandidatePath(layout escapeLayout) string {
	return filepath.Join(layout.builds, "current", workspaceBundleName)
}

func existingEscapeCandidate(layout escapeLayout) (string, error) {
	current := escapeCandidatePath(layout)
	legacy := filepath.Join(filepath.Dir(current), "Claude Science.app")
	_, currentErr := os.Lstat(current)
	_, legacyErr := os.Lstat(legacy)
	switch {
	case currentErr == nil && errors.Is(legacyErr, os.ErrNotExist):
		return current, nil
	case legacyErr == nil && errors.Is(currentErr, os.ErrNotExist):
		return legacy, nil
	case !errors.Is(currentErr, os.ErrNotExist) || !errors.Is(legacyErr, os.ErrNotExist):
		return "", errors.New("无法确认当前工作区构建的归属")
	default:
		return "", os.ErrNotExist
	}
}

func identifyWorkspaceBundle(app string) (appIdentity, error) {
	invalid := errors.New("工作区运行组件签名或身份无效")
	id := appIdentity{Version: escapePinnedVersion}
	resolved, err := filepath.EvalSymlinks(app)
	if err != nil || resolved != app || filepath.Base(app) != workspaceBundleName {
		return appIdentity{}, invalid
	}
	if err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run(); err != nil {
		return appIdentity{}, invalid
	}
	cli, err := bundledCLI(app)
	if err != nil {
		return appIdentity{}, err
	}
	if err := exec.Command("/usr/bin/codesign", "--verify", "--strict", "--architecture", "arm64", cli).Run(); err != nil {
		return appIdentity{}, invalid
	}
	out, err := exec.Command("/usr/bin/codesign", "-dvvv", app).CombinedOutput()
	if err != nil {
		return appIdentity{}, invalid
	}
	fields := make(map[string]string)
	for line := range strings.SplitSeq(string(out), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			fields[key] = value
		}
	}
	id.CDHash = fields["CDHash"]
	if fields["Identifier"] != workspaceBundleID || fields["Format"] != "bundle" || fields["Signature"] != "adhoc" || !escapeCDHashPattern.MatchString(id.CDHash) {
		return appIdentity{}, invalid
	}
	return id, nil
}

func verifyEscapeOfficialSource(app string) (appIdentity, error) {
	id, err := identifyApp(app)
	if err != nil || id != pinnedEscapeSourceIdentity() {
		return appIdentity{}, errors.New("需要经过验签且指纹匹配的官方 macOS arm64 " + escapePinnedVersion + " 原包")
	}
	cli, err := appFileHash(filepath.Join(app, "Contents/Resources/bin/claude-science"))
	if err != nil || cli != escapePinnedCLIHash {
		return appIdentity{}, errors.New("官方 CLI 指纹与补丁不匹配")
	}
	asar, err := appFileHash(filepath.Join(app, "Contents/Resources/app.asar"))
	if err != nil || asar != escapePinnedASARHash {
		return appIdentity{}, errors.New("官方 ASAR 指纹与补丁不匹配")
	}
	return id, nil
}

// A blank source uses the installed official app as a read-only build input.
// A previously saved, verified 0.1.75 source also follows that default so an
// existing workspace can upgrade without asking for another copy of the app.
func resolveEscapeSource(source string) (string, appIdentity, error) {
	if source == "" {
		source = escapeInstalledPath()
		id, err := verifyEscapeOfficialSource(source)
		return source, id, err
	}
	source = filepath.Clean(source)
	id, err := verifyEscapeOfficialSource(source)
	if err == nil {
		return source, id, nil
	}
	if old, oldErr := identifyApp(source); oldErr == nil && old == legacyEscapeSource {
		return resolveEscapeSource("")
	}
	return source, id, err
}

func appFileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func escapeReceiptPath(app string) string {
	return filepath.Join(filepath.Dir(app), "manager-receipt.json")
}

func readEscapeReceipt(app string) (escapeBuildReceipt, error) {
	var receipt escapeBuildReceipt
	b, err := ensureOwnedFile(escapeReceiptPath(app), 16<<10)
	if err != nil || json.Unmarshal(b, &receipt) != nil || receipt.Schema != 1 ||
		(receipt.Source != pinnedEscapeSourceIdentity() && receipt.Source != legacyEscapeSource) {
		return escapeBuildReceipt{}, errors.New("构建凭据无效")
	}
	canonicalBase, baseErr := canonicalEscapeBase(receipt.Base)
	if baseErr != nil || canonicalBase != receipt.Base || !escapeModelID.MatchString(receipt.Model) ||
		receipt.Candidate.Version != receipt.Source.Version || receipt.Candidate.Official ||
		!escapeCDHashPattern.MatchString(receipt.Candidate.CDHash) ||
		!escapeSHA256Pattern.MatchString(receipt.CLI) ||
		receipt.Runtime < 0 || receipt.Runtime > escapeRuntimeRevision ||
		(receipt.Runtime >= escapeBundleRevision && (receipt.ASAR != "" || receipt.Source != pinnedEscapeSourceIdentity() || filepath.Base(app) != workspaceBundleName)) ||
		(receipt.Runtime < escapeBundleRevision && (!escapeSHA256Pattern.MatchString(receipt.ASAR) || filepath.Base(app) != "Claude Science.app")) {
		return escapeBuildReceipt{}, errors.New("构建凭据字段无效")
	}
	return receipt, nil
}

func verifyEscapeCandidate(app, home string, p escapePrefs, expectedSource appIdentity) (appIdentity, error) {
	receipt, err := readEscapeReceipt(app)
	if err != nil || receipt.Base != p.Base || receipt.Model != p.Model || receipt.Source != expectedSource {
		return appIdentity{}, errors.New("构建凭据与所选设置不匹配")
	}
	var id appIdentity
	if receipt.Runtime >= escapeBundleRevision {
		id, err = identifyWorkspaceBundle(app)
	} else {
		id, err = identifyApp(app)
	}
	if err != nil || id != receipt.Candidate {
		return appIdentity{}, errors.New("工作区与构建凭据中的本地签名版本不匹配")
	}
	cli, err := appFileHash(filepath.Join(app, "Contents/Resources/bin/claude-science"))
	if err != nil || cli != receipt.CLI {
		return appIdentity{}, errors.New("CLI 指纹与构建凭据不匹配")
	}
	if receipt.ASAR != "" {
		asar, err := appFileHash(filepath.Join(app, "Contents/Resources/app.asar"))
		if err != nil || asar != receipt.ASAR {
			return appIdentity{}, errors.New("旧工作区资源指纹与构建凭据不匹配")
		}
	}
	var config struct {
		Schema      int    `json:"schema"`
		BaseURL     string `json:"baseURL"`
		Model       string `json:"model"`
		CLISHA256   string `json:"cliSHA256"`
		ManagerHome string `json:"managerHome"`
	}
	manifest, err := os.ReadFile(filepath.Join(app, "Contents/Resources/local-instance.json"))
	if err != nil || json.Unmarshal(manifest, &config) != nil || config.Schema != 1 || config.BaseURL != p.Base || config.Model != p.Model || config.CLISHA256 != cli || config.ManagerHome != home {
		return appIdentity{}, errors.New("本地 API 设置或隔离目录校验失败")
	}
	return id, nil
}

func pinnedEscapeSourceIdentity() appIdentity {
	return appIdentity{Version: escapePinnedVersion, CDHash: escapePinnedCDHash, Official: true}
}

func moveEscapeCandidateAside(builds, candidateParent, prefix string) (string, error) {
	if filepath.Dir(candidateParent) != builds || filepath.Base(candidateParent) != "current" {
		return "", errors.New("构建路径不在隔离目录内")
	}
	info, err := os.Lstat(candidateParent)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || int(stat.Uid) != os.Getuid() {
		return "", errors.New("构建目录身份无法确认，未移动")
	}
	destination, err := os.MkdirTemp(builds, prefix)
	if err != nil {
		return "", err
	}
	if err := os.Remove(destination); err != nil {
		return "", err
	}
	if err := os.Rename(candidateParent, destination); err != nil {
		return "", err
	}
	return destination, nil
}

func ensureEscapeCandidate(ctx context.Context, p escapePrefs) (string, escapeLayout, error) {
	base, err := canonicalEscapeBase(p.Base)
	if err != nil {
		return "", escapeLayout{}, err
	}
	p.Base = base
	if !escapeModelID.MatchString(p.Model) {
		return "", escapeLayout{}, errors.New("请选择 API 模型目录中的精确模型 ID")
	}
	layout, err := escapeLayoutForUser()
	if err != nil {
		return "", escapeLayout{}, err
	}
	if err := ensureEscapeHome(layout); err != nil {
		return "", escapeLayout{}, err
	}
	candidate := escapeCandidatePath(layout)
	candidateParent := filepath.Dir(candidate)
	if err := ensurePrivateDir(layout.builds); err != nil {
		return "", escapeLayout{}, err
	}
	if info, err := os.Lstat(candidateParent); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			return "", escapeLayout{}, errors.New("当前构建目录类型或权限异常")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() {
			return "", escapeLayout{}, errors.New("当前构建目录所有者异常")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", escapeLayout{}, err
	}
	var previous string
	var previousReceipt escapeBuildReceipt
	if existing, err := existingEscapeCandidate(layout); err == nil {
		oldReceipt, receiptErr := readEscapeReceipt(existing)
		if receiptErr != nil {
			return "", escapeLayout{}, errors.New("现有工作区构建不受管理器凭据认可，未替换")
		}
		previousReceipt = oldReceipt
		oldPrefs := escapePrefs{Base: oldReceipt.Base, Model: oldReceipt.Model}
		if _, verifyErr := verifyEscapeCandidate(existing, layout.home, oldPrefs, oldReceipt.Source); verifyErr != nil {
			return "", escapeLayout{}, errors.New("现有工作区构建校验失败")
		}
		if oldReceipt.matchesWorkspace(p, pinnedEscapeSourceIdentity()) {
			if p.Source != "" {
				if _, _, err := resolveEscapeSource(p.Source); err != nil {
					return "", escapeLayout{}, err
				}
			}
			return existing, layout, nil
		}
		oldCLI, cliErr := bundledCLI(existing)
		if cliErr != nil {
			return "", escapeLayout{}, cliErr
		}
		oldStatus, statusErr := escapeInstanceRunning(ctx, existing, oldCLI, layout.home)
		if statusErr != nil || oldStatus.Running {
			return "", escapeLayout{}, errors.New("请先停止当前工作区，再准备新配置")
		}
		if desktop, desktopErr := escapeDesktopRunning(existing); desktopErr != nil || desktop {
			return "", escapeLayout{}, errors.New("请先关闭以前打开的独立桌面窗口")
		}
		previous = "pending"
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", escapeLayout{}, err
	}
	source, sourceID, err := resolveEscapeSource(p.Source)
	if err != nil {
		return "", escapeLayout{}, err
	}
	runtimeDir, err := escapeRuntime()
	if err != nil {
		return "", escapeLayout{}, err
	}
	stage, err := os.MkdirTemp(layout.builds, ".build-*")
	if err != nil {
		return "", escapeLayout{}, err
	}
	defer os.RemoveAll(stage)
	output := filepath.Join(stage, workspaceBundleName)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	out, err := runEscapeBuilder(ctx, runtimeDir, layout.home,
		"build", "--source", source, "--api-base", p.Base, "--model", p.Model,
		"--output", output, "--manager-home", layout.home)
	if err != nil {
		return "", escapeLayout{}, err
	}
	var result escapeBuildResult
	if json.Unmarshal(out, &result) != nil || result.Status != "built and smoke-tested" || result.Bundle.CDHash == "" || result.Bundle.CLI == "" || result.Validation["native_settings"] != "passed" || result.Validation["native_session"] != "passed" || result.Validation["native_cold_daemon_restart"] != "passed" {
		return "", escapeLayout{}, errors.New("CS 启动检查失败，请检查模型目录和后台状态")
	}
	candidateID, err := identifyWorkspaceBundle(output)
	if err != nil || candidateID.CDHash != result.Bundle.CDHash || candidateID.Official || candidateID.Version != sourceID.Version {
		return "", escapeLayout{}, errors.New("构建产物身份校验失败")
	}
	cliHash, err := appFileHash(filepath.Join(output, "Contents/Resources/bin/claude-science"))
	if err != nil || cliHash != result.Bundle.CLI {
		return "", escapeLayout{}, errors.New("CLI 构建指纹校验失败")
	}
	receipt := escapeBuildReceipt{Schema: 1, Runtime: escapeRuntimeRevision, Base: p.Base, Model: p.Model, Source: sourceID, Candidate: candidateID, CLI: cliHash}
	b, _ := json.Marshal(receipt)
	if err := os.WriteFile(escapeReceiptPath(output), append(b, '\n'), 0600); err != nil {
		return "", escapeLayout{}, err
	}
	if err := ensurePrivateDir(layout.builds); err != nil {
		return "", escapeLayout{}, err
	}
	if previous != "" {
		if err := bindLegacyEscapeModel(layout.home, previousReceipt); err != nil {
			return "", escapeLayout{}, err
		}
		previous, err = moveEscapeCandidateAside(layout.builds, candidateParent, ".previous-*")
		if err != nil {
			return "", escapeLayout{}, err
		}
	}
	if err := os.Rename(stage, candidateParent); err != nil {
		if previous != "" {
			if _, statErr := os.Lstat(candidateParent); errors.Is(statErr, os.ErrNotExist) {
				if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
					return "", escapeLayout{}, fmt.Errorf("新构建发布失败；旧工作区保存在隔离目录 %s：%w", filepath.Base(previous), err)
				}
			}
		}
		return "", escapeLayout{}, err
	}
	if _, err := verifyEscapeCandidate(candidate, layout.home, p, sourceID); err != nil {
		rejected, quarantineErr := moveEscapeCandidateAside(layout.builds, candidateParent, ".rejected-*")
		if quarantineErr != nil {
			return "", escapeLayout{}, fmt.Errorf("新构建校验失败，产物仍留在 current；隔离失败：%w", err)
		}
		if previous == "" {
			return "", escapeLayout{}, fmt.Errorf("新构建校验失败；未验证产物保存在隔离目录 %s：%w", filepath.Base(rejected), err)
		}
		if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
			return "", escapeLayout{}, fmt.Errorf("新构建校验失败；旧工作区位于 %s，新产物位于 %s：%w", filepath.Base(previous), filepath.Base(rejected), err)
		}
		return "", escapeLayout{}, fmt.Errorf("新构建校验失败；旧工作区已恢复，新产物保存在 %s：%w", filepath.Base(rejected), err)
	}
	return candidate, layout, nil
}

func escapeCommand(ctx context.Context, cli, home string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = home
	cmd.Env = escapeEnv(home)
	cmd.WaitDelay = time.Second
	return cmd
}

type escapeStatusRecord struct {
	Running             bool   `json:"running"`
	Port                int    `json:"port"`
	ActiveFrames        *int   `json:"active_frames"`
	ActiveConversations *int   `json:"active_conversations"`
	PID                 int    `json:"pid"`
	StartedAt           string `json:"started_at"`
	DataDir             string `json:"data_dir"`
	Boot                string `json:"boot"`
}

type escapeLockRecord struct {
	PID          int    `json:"pid"`
	Port         int    `json:"port"`
	StartedAt    string `json:"started_at"`
	RequireToken bool   `json:"require_token"`
	Sock         string `json:"sock"`
}

func readEscapeLock(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || int(stat.Uid) != os.Getuid() || stat.Nlink != 1 || info.Size() > 16<<10 {
		return nil, errors.New("守护进程凭据文件类型或所有者异常")
	}
	return io.ReadAll(io.LimitReader(file, (16<<10)+1))
}

func escapeLiveDaemonStatus(ctx context.Context, app, home string) (escapeStatusRecord, error) {
	var live escapeStatusRecord
	root := filepath.Join(home, ".claude-science")
	lockBytes, err := readEscapeLock(filepath.Join(root, "operon.lock"))
	if err != nil {
		return live, err
	}
	var lock escapeLockRecord
	if json.Unmarshal(lockBytes, &lock) != nil || lock.PID < 2 || lock.Port < 1 || lock.Port > 65535 ||
		lock.StartedAt == "" || !lock.RequireToken || lock.Sock != filepath.Join(root, "daemon.sock") {
		return live, errors.New("守护进程凭据无效")
	}
	cli, err := bundledCLI(app)
	if err != nil {
		return live, err
	}
	check := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(lock.PID), "-Ffn", "-d", "txt", "--", cli)
	out, err := check.Output()
	if err != nil || !strings.Contains(string(out), "ftxt\n") || !strings.Contains(string(out), "n"+cli+"\n") {
		return live, errors.New("守护进程可执行文件身份不匹配")
	}
	port := strconv.Itoa(lock.Port)
	check = exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(lock.PID), "-Fn", "-iTCP:"+port, "-sTCP:LISTEN")
	out, err = check.Output()
	if err != nil || !strings.Contains(string(out), "n127.0.0.1:"+port+"\n") {
		return live, errors.New("守护进程回环监听地址不匹配")
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "n") && line != "n127.0.0.1:"+port && line != "n[::1]:"+port {
			return live, errors.New("守护进程监听地址超出回环范围")
		}
	}
	transport := &http.Transport{Proxy: nil}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("状态请求拒绝重定向")
	}}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/daemon/status", lock.Port), nil)
	if err != nil {
		return live, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return live, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return live, errors.New("守护进程状态不可用")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&live); err != nil {
		return live, err
	}
	if live.PID != lock.PID || live.Port != lock.Port || live.StartedAt != lock.StartedAt || live.DataDir != root || live.Boot != "serving" || live.ActiveFrames == nil || live.ActiveConversations == nil {
		return live, errors.New("守护进程状态与凭据不匹配")
	}
	return live, nil
}

func escapeInstanceRunning(ctx context.Context, app, cli, home string) (escapeStatusRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := escapeCommand(ctx, cli, home, "status").Output()
	var status escapeStatusRecord
	var result struct {
		Running *bool `json:"running"`
	}
	if json.Unmarshal(out, &result) != nil || result.Running == nil {
		return status, errors.New("无法核实工作区状态")
	}
	status.Running = *result.Running
	var exit *exec.ExitError
	if err != nil && !(!status.Running && errors.As(err, &exit) && exit.ExitCode() > 0) {
		return status, errors.New("无法读取工作区状态")
	}
	if !status.Running {
		return status, nil
	}
	status, err = escapeLiveDaemonStatus(ctx, app, home)
	if err != nil {
		return status, errors.New("无法核实守护进程身份和活动任务状态")
	}
	status.Running = true
	return status, nil
}

func escapeDesktopPID(app string) (int, error) {
	if filepath.Ext(app) != ".app" {
		return 0, nil
	}
	out, err := exec.Command("/bin/ps", "-U", strconv.Itoa(os.Getuid()), "-ww", "-o", "pid=,comm=").Output()
	if err != nil {
		return 0, err
	}
	executable := filepath.Join(app, "Contents/MacOS/ClaudeScience")
	pid := 0
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || strings.Join(fields[1:], " ") != executable {
			continue
		}
		value, parseErr := strconv.Atoi(fields[0])
		if parseErr != nil || (pid != 0 && pid != value) {
			return 0, errors.New("桌面进程不唯一")
		}
		pid = value
	}
	if pid == 0 {
		return 0, nil
	}
	check := exec.Command("/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-Ffn", "-d", "txt", "--", executable)
	if result, err := check.Output(); err != nil || !strings.Contains(string(result), "ftxt\n") || !strings.Contains(string(result), "n"+executable+"\n") {
		return 0, errors.New("桌面进程身份无法验证")
	}
	return pid, nil
}

func escapeDesktopRunning(app string) (bool, error) {
	pid, err := escapeDesktopPID(app)
	return pid != 0, err
}

func (r escapeBuildReceipt) matchesWorkspace(p escapePrefs, source appIdentity) bool {
	return r.Runtime == escapeRuntimeRevision && r.Base == p.Base && r.Model == p.Model && r.Source == source
}

func verifiedWorkspace(layout escapeLayout) (string, escapeBuildReceipt, error) {
	app, err := existingEscapeCandidate(layout)
	if err != nil {
		return "", escapeBuildReceipt{}, err
	}
	receipt, err := readEscapeReceipt(app)
	if err == nil {
		prefs := escapePrefs{Base: receipt.Base, Model: receipt.Model}
		_, err = verifyEscapeCandidate(app, layout.home, prefs, receipt.Source)
	}
	return app, receipt, err
}

func inspectEscapePrefs(ctx context.Context, p escapePrefs) (workspaceState, error) {
	unknown := workspaceState{Unknown: true}
	layout, err := escapeLayoutForUser()
	if err != nil {
		return unknown, err
	}
	app, receipt, err := verifiedWorkspace(layout)
	if errors.Is(err, os.ErrNotExist) {
		return workspaceState{}, nil
	}
	if err != nil {
		return unknown, err
	}
	cli, err := bundledCLI(app)
	if err != nil {
		return unknown, err
	}
	status, err := escapeInstanceRunning(ctx, app, cli, layout.home)
	if err != nil {
		return unknown, err
	}
	desktop, err := escapeDesktopRunning(app)
	if err != nil {
		return unknown, err
	}
	return workspaceState{
		Configured: receipt.matchesWorkspace(p, pinnedEscapeSourceIdentity()),
		Running:    status.Running || desktop,
		Model:      receipt.Model,
	}, nil
}

// Access the existing verified daemon only, even when the launcher contains
// an unfinished draft for a different model.
func runningWorkspaceLink(ctx context.Context, saved escapePrefs) (string, error) {
	layout, err := escapeLayoutForUser()
	if err != nil {
		return "", err
	}
	app, receipt, err := verifiedWorkspace(layout)
	if err != nil || !receipt.matchesWorkspace(saved, pinnedEscapeSourceIdentity()) {
		return "", errors.New("当前工作区与已保存配置不符，请刷新状态")
	}
	cli, err := bundledCLI(app)
	if err != nil {
		return "", err
	}
	status, err := escapeInstanceRunning(ctx, app, cli, layout.home)
	if err != nil || !status.Running {
		return "", errors.New("未检测到正在运行的工作区，请重新启动网页端")
	}
	return escapeWorkspaceURL(ctx, cli, layout.home, status.Port)
}

// Window and browser each receive a new one-time link from the same daemon.
func launchEscapeWorkspace(ctx context.Context, app string, layout escapeLayout, model string) (string, workspaceState, error) {
	state := workspaceState{Configured: true, Model: model}
	cli, err := bundledCLI(app)
	if err != nil {
		return "", state, err
	}
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	status, err := escapeInstanceRunning(ctx, app, cli, layout.home)
	if err != nil {
		state.Unknown = true
		return "", state, err
	}
	if !status.Running {
		startErr := escapeCommand(ctx, cli, layout.home, "serve", "--no-browser", "--detached", "--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0").Run()
		grace, cancel := context.WithTimeout(ctx, 15*time.Second)
		status, err = waitForWorkspace(grace, app, cli, layout.home, true)
		cancel()
		if err != nil {
			state.Unknown = true
			if startErr != nil {
				return "", state, errors.New("后台启动失败，请刷新工作区状态后重试")
			}
			return "", state, err
		}
	}
	state.Running = true
	target, err := escapeWorkspaceURL(ctx, cli, layout.home, status.Port)
	return target, state, err
}

func escapeWorkspaceURL(ctx context.Context, cli, home string, port int) (string, error) {
	linkCtx, cancelLink := context.WithTimeout(ctx, 8*time.Second)
	defer cancelLink()
	out, err := escapeCommand(linkCtx, cli, home, "url").Output()
	if err != nil {
		return "", errors.New("工作区已运行，暂时无法获取打开链接。请重试")
	}
	return checkedLocalWorkspaceURL(strings.TrimSpace(string(out)), port)
}

func waitForWorkspace(ctx context.Context, app, cli, home string, running bool) (escapeStatusRecord, error) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := escapeInstanceRunning(ctx, app, cli, home)
		if err == nil && status.Running == running {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return escapeStatusRecord{}, errors.New("等待工作区状态变化超时，请刷新状态")
		case <-ticker.C:
		}
	}
}

func stopEscapeWorkspace(ctx context.Context) error {
	layout, err := escapeLayoutForUser()
	if err != nil {
		return err
	}
	app, _, err := verifiedWorkspace(layout)
	if err != nil {
		return err
	}
	cli, err := bundledCLI(app)
	if err != nil {
		return err
	}
	status, err := escapeInstanceRunning(ctx, app, cli, layout.home)
	if err != nil {
		return err
	}
	if status.Running && (*status.ActiveFrames != 0 || *status.ActiveConversations != 0) {
		return errors.New("工作区仍有活动任务，请在任务结束后再停止")
	}
	if desktop, err := escapeDesktopRunning(app); err != nil {
		return err
	} else if desktop {
		return errors.New("请先关闭此工作区以前打开的独立桌面窗口")
	}
	if !status.Running {
		return nil
	}
	stopCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := escapeCommand(stopCtx, cli, layout.home, "stop").Run(); err != nil {
		return errors.New("停止工作区失败，请确认工作已保存且任务已结束")
	}
	_, err = waitForWorkspace(stopCtx, app, cli, layout.home, false)
	return err
}
