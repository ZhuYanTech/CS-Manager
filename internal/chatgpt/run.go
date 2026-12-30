package chatgpt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Discover queries the local Codex app server for the current account's
// plan, visible models, and (when available) quota windows.
func Discover(ctx context.Context, apps []string) (Catalog, error) {
	lookup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	path, err := Find(lookup, apps)
	if err == nil {
		var catalog Catalog
		catalog, err = serve(lookup, path)
		// A stalled quota endpoint must not hide an already populated catalog.
		if ctx.Err() == nil && len(catalog.Models) > 0 {
			return catalog, nil
		}
	}
	switch lookup.Err() {
	case context.DeadlineExceeded:
		err = errors.New("ChatGPT 响应超时，请检查网络后重试。")
	case context.Canceled:
		err = errors.New("已取消 ChatGPT 检测。")
	}
	return Catalog{}, err
}

func serve(ctx context.Context, path string) (Catalog, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return Catalog{}, errors.New("无法定位本机 ChatGPT 用户目录。")
	}
	dir, err := os.MkdirTemp("", "cs-manager-chatgpt-*")
	if err != nil {
		return Catalog{}, errors.New("无法创建 ChatGPT 临时目录。")
	}
	defer os.RemoveAll(dir)
	cmd := Command(ctx, path, home, dir, "app-server", "--stdio",
		"--forced-login-method", "chatgpt", "--log-dir", dir,
		"-c", `model_provider="openai"`)
	in, err := cmd.StdinPipe()
	if err != nil {
		return Catalog{}, errProtocol
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return Catalog{}, errProtocol
	}
	// Some helpers can inherit the parent's pipe. Killing the server alone
	// would leave Scanner blocked on a descriptor held by a descendant.
	kill := cmd.Cancel
	cmd.Cancel = func() error {
		out.Close()
		in.Close()
		return kill()
	}
	if cmd.Start() != nil {
		return Catalog{}, errProtocol
	}
	defer func() {
		in.Close()
		timer := time.AfterFunc(2*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		timer.Stop()
	}()
	s, err := connect(out, in)
	if err != nil {
		return Catalog{}, err
	}
	return readCatalog(s)
}

// Command uses the host user's default Codex login. Neither the workspace's
// environment nor provider keys are forwarded to discovery or inference.
func Command(ctx context.Context, bin, home, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	configureCommand(cmd, home, dir)
	return cmd
}
