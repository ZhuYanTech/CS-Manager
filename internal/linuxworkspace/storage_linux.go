// Package linuxworkspace runs the same private Science runtime on Linux and
// inside WSL. It never changes the original CLI or the user's Science home.
package linuxworkspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace/privatepath"
	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
	"golang.org/x/sys/unix"
)

const (
	marker     = "CS Manager isolated Escape data\n"
	executable = "bin/claude-science"
	receipt    = ".manager-digest"
)

var (
	hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	errStorage  = errors.New("自定义模式目录权限或文件异常，请检查 ~/.cs-manager/science。")
	errPayload  = errors.New("自定义运行组件校验失败，请检查安装和目录权限。")
	errBusy     = errors.New("另一管理器正在使用自定义模式，请先关闭原管理器。")
)

type config struct {
	Schema      int    `json:"schema"`
	Provider    string `json:"provider"`
	BaseURL     string `json:"baseURL"`
	Model       string `json:"model"`
	CLISHA256   string `json:"cliSHA256"`
	ManagerHome string `json:"managerHome"`
}

func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid() && (info.IsDir() || st.Nlink == 1)
}

func privateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return errStorage
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || !owned(info) || info.Mode().Perm() != 0700 {
		return errStorage
	}
	return nil
}

func privateFile(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !owned(info) || !info.Mode().IsRegular() || info.Mode()&(0077|os.ModeSetuid|os.ModeSetgid) != 0 {
		f.Close()
		return nil, errStorage
	}
	return f, nil
}

func initialize(path, text string, exact bool) error {
	f, err := privateFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err == nil {
		_, err = f.WriteString(text)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			return errStorage
		}
		return nil
	}
	if !errors.Is(err, os.ErrExist) {
		return errStorage
	}
	f, err = privateFile(path, os.O_RDONLY)
	if err != nil {
		return errStorage
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() > 64<<10 {
		return errStorage
	}
	if exact {
		b, err := io.ReadAll(io.LimitReader(f, int64(len(text)+1)))
		if err != nil || string(b) != text {
			return errStorage
		}
	}
	return nil
}

func acquire() (*Session, error) {
	if os.Geteuid() == 0 || os.Geteuid() != os.Getuid() {
		return nil, errors.New("请用 Linux 普通用户启动自定义模式。")
	}
	user, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(user) {
		return nil, errStorage
	}
	user, err = filepath.EvalSymlinks(user)
	if err != nil {
		return nil, errStorage
	}
	if info, err := os.Stat(user); err != nil || !info.IsDir() || !owned(info) || !privatepath.Trusted(user, info) {
		return nil, errStorage
	}
	parent := filepath.Join(user, ".cs-manager")
	root := filepath.Join(parent, "science")
	home := filepath.Join(root, "home")
	if len(filepath.Join(home, ".claude-science/daemon.sock")) >= 108 {
		return nil, errors.New("用户主目录路径过长，无法创建本机套接字。")
	}
	for _, p := range []string{parent, root, home} {
		if err := privateDir(p); err != nil {
			return nil, err
		}
	}
	lease, err := privateFile(filepath.Join(home, ".claude-science-maintenance.lock"), os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, errStorage
	}
	if unix.Flock(int(lease.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		lease.Close()
		return nil, errBusy
	}
	return &Session{home: home, runtime: filepath.Join(root, "runtime"), lease: lease}, nil
}

func (s *Session) prepareHome() error {
	if err := initialize(filepath.Join(s.home, ".cs-manager-escape-home"), marker, true); err != nil {
		return err
	}
	for _, name := range []string{"tmp", "cache", "config", "share", ".claude-science"} {
		if err := privateDir(filepath.Join(s.home, name)); err != nil {
			return err
		}
	}
	data := filepath.Join(s.home, ".claude-science")
	// Do not replace or read an existing key. The native key loader checks its content.
	if info, err := os.Lstat(filepath.Join(data, "encryption.key")); err == nil {
		if !owned(info) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return errStorage
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errStorage
	} else if _, err := os.Lstat(filepath.Join(data, "operon-cli.db")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("自定义项目库缺少原始加密密钥，请先从备份恢复。")
	}
	return initialize(filepath.Join(data, "config.toml"), "host = \"127.0.0.1\"\nport = 3425\n[conda]\nauto_install = false\n", false)
}

func original(source string) ([]byte, error) {
	if source == "" {
		user, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(user) {
			return nil, errStorage
		}
		for _, path := range []string{filepath.Join(user, ".local/bin/claude-science"), filepath.Join(user, ".local/share/cs-manager/bin/claude-science"), "/usr/local/bin/claude-science", "/usr/bin/claude-science", "/opt/Claude Science/claude-science"} {
			if st, e := os.Stat(path); e == nil && st.Mode().IsRegular() {
				source = path
				break
			}
		}
	}
	bad := errors.New("未找到可读取的官方 Claude Science Linux x64 程序，请先安装。")
	if !filepath.IsAbs(source) {
		return nil, bad
	}
	target, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, bad
	}
	f, err := os.OpenFile(target, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 256<<20 {
		return nil, bad
	}
	b := make([]byte, st.Size())
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, bad
	}
	return b, nil
}

func (s *Session) payload(source, model, provider string, bootstrap, adapter []byte) (map[string][]byte, error) {
	if !hashPattern.MatchString(provider) || !localmodel.ValidWorkspaceID(model) || len(bootstrap) == 0 || len(adapter) == 0 {
		return nil, errors.New("自定义模型或运行配置无效。")
	}
	b, err := original(source)
	if err != nil {
		return nil, err
	}
	binary, web, err := workspaceassets.BuildLinux(b)
	if err != nil {
		return nil, errors.New("自定义模式需要通过校验的 Claude Science 0.1.76 Linux x64 官方程序。")
	}
	cfg, _ := json.Marshal(config{Schema: 1, BaseURL: "http://127.0.0.1:1", Provider: provider, Model: model, ManagerHome: s.home, CLISHA256: fmt.Sprintf("%x", sha256.Sum256(binary))})
	files := map[string][]byte{executable: binary, "local-instance.json": cfg, "release-bootstrap.cjs": bootstrap, "local-runtime.cjs": adapter}
	for name, content := range web {
		if !fs.ValidPath(name) || name == "." {
			return nil, errPayload
		}
		files["local-web-dist/"+name] = content
	}
	return files, nil
}

func checksum(hashes map[string][32]byte) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(hashes)) {
		sum := hashes[name]
		h.Write([]byte(name + "\x00"))
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func payloadDigest(files map[string][]byte) string {
	hashes := make(map[string][32]byte, len(files))
	for path, b := range files {
		hashes[path] = sha256.Sum256(b)
	}
	return checksum(hashes)
}

// Check the entire private runtime before executing even its status command.
// The local receipt allows Stop to work after removing the model or source.
func verify(root string) (string, error) {
	hashes := map[string][32]byte{}
	var expected []byte
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil || !owned(info) || info.Mode().Perm()&0077 != 0 {
			return errPayload
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		canExecute := info.Mode().Perm()&0100 != 0
		if err != nil || !info.Mode().IsRegular() || canExecute != (rel == executable) {
			return errPayload
		}
		f, err := privateFile(path, os.O_RDONLY)
		if err != nil {
			return errPayload
		}
		defer f.Close()
		if rel == receipt {
			expected, err = io.ReadAll(io.LimitReader(f, 65))
			return err
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return errPayload
		}
		hashes[rel] = [32]byte(h.Sum(nil))
		return nil
	})
	if err != nil || !bytes.Equal(expected, []byte(checksum(hashes))) {
		return "", errPayload
	}
	for _, key := range []string{executable, "local-instance.json", "release-bootstrap.cjs", "local-runtime.cjs"} {
		if _, ok := hashes[key]; !ok {
			return "", errPayload
		}
	}
	return string(expected), nil
}

func (s *Session) publish(ctx context.Context, files map[string][]byte) error {
	expected := payloadDigest(files)
	_, err := os.Lstat(s.runtime)
	exists := err == nil
	if exists {
		current, err := verify(s.runtime)
		if err != nil {
			return err
		}
		if current == expected {
			return nil
		}
		status, err := s.status(ctx)
		if err != nil || *status.Running {
			return errors.New("当前自定义后台仍在运行或状态未知，请先停止再切换配置。")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errStorage
	}
	stage, err := os.MkdirTemp(filepath.Dir(s.runtime), ".build-")
	if err != nil {
		return errStorage
	}
	defer os.RemoveAll(stage)
	for rel, content := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fs.ValidPath(rel) || rel == "." || rel == receipt {
			return errPayload
		}
		name := filepath.Join(stage, rel)
		mode := os.FileMode(0600)
		if rel == executable {
			mode = 0700
		}
		if os.MkdirAll(filepath.Dir(name), 0700) != nil || os.WriteFile(name, content, mode) != nil {
			return errStorage
		}
	}
	if os.WriteFile(filepath.Join(stage, receipt), []byte(expected), 0600) != nil {
		return errStorage
	}
	if got, err := verify(stage); err != nil || got != expected {
		return errPayload
	}
	flags := uint(unix.RENAME_NOREPLACE)
	if exists {
		flags = unix.RENAME_EXCHANGE
	}
	if unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, s.runtime, flags) != nil {
		return errStorage
	}
	return nil
}
