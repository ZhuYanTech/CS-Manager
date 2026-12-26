package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// These names are persisted on disk. Upgrades must reuse existing profiles.
const workspaceDirName = "escape-workspace"

const workspaceMarker = "CS Manager isolated Escape data\n"

var workspaceSupportDir = defaultSupportDir

type workspaceLayout struct {
	support, root, home, builds string
}

func defaultSupportDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("无法定位 macOS 用户目录")
	}
	return filepath.Join(home, "Library", "Application Support", "CS Manager"), nil
}

func userWorkspace() (workspaceLayout, error) {
	support, err := workspaceSupportDir()
	if err != nil {
		return workspaceLayout{}, err
	}
	root := filepath.Join(support, workspaceDirName)
	return workspaceLayout{support: support, root: root, home: filepath.Join(root, "home"), builds: filepath.Join(root, "builds")}, nil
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
	return checkPrivateDir(path)
}

func checkPrivateDir(path string) error {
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
	return readOwnedFile(path, max, true)
}

func ownedRegularFile(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && int(stat.Uid) == os.Getuid() && stat.Nlink == 1
}

func readOwnedFile(path string, max int64, private bool) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !ownedRegularFile(info) || private && info.Mode().Perm()&0077 != 0 || info.Size() > max {
		return nil, errors.New("工作区文件类型、所有者、大小或权限异常")
	}
	b, err := io.ReadAll(io.LimitReader(file, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("工作区文件过大")
	}
	return b, err
}

func prepareWorkspaceHome(layout workspaceLayout) error {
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
		if _, err = f.WriteString(workspaceMarker); err != nil {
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
	} else if b, readErr := ensureOwnedFile(marker, 128); readErr != nil || string(b) != workspaceMarker {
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
	if err == nil && ownedRegularFile(info) && info.Size() > 0 && info.Mode().Perm()&0077 == 0 {
		return nil
	}
	return errors.New("本地 encryption.key 文件异常，请检查原密钥及文件权限")
}

func workspacePrefsPath(layout workspaceLayout) string {
	return filepath.Join(layout.root, "settings.json")
}

func loadWorkspacePrefs() workspacePrefs {
	layout, err := userWorkspace()
	if err != nil || ensureOwnedParent(layout.support) != nil || ensurePrivateDir(layout.support) != nil || ensurePrivateDir(layout.root) != nil {
		return workspacePrefs{Base: "http://127.0.0.1:3425"}
	}
	b, err := ensureOwnedFile(workspacePrefsPath(layout), 4096)
	if err != nil {
		return workspacePrefs{Base: "http://127.0.0.1:3425"}
	}
	var p workspacePrefs
	if json.Unmarshal(b, &p) != nil || p.Base == "" {
		return workspacePrefs{Base: "http://127.0.0.1:3425"}
	}
	return p
}

func saveWorkspacePrefs(layout workspaceLayout, p workspacePrefs) error {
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
	return replacePrivateSettings(workspacePrefsPath(layout), b, 4096)
}

func replacePrivateSettings(path string, b []byte, limit int64) error {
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
func bindLegacyModel(home string, receipt buildReceipt) error {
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
	return replacePrivateSettings(path, b, limit)
}

func workspaceOrigin(raw string) (string, error) {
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
