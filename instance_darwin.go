package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// The signed bundle is the source of the CLI even if another one is on PATH.
func bundledCLI(app string) (string, error) {
	path := filepath.Join(app, "Contents", "Resources", "bin", "claude-science")
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return "", errors.New("此应用缺少可验证的本地实例组件，请检查官方更新")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", errors.New("本地实例组件不可执行，请检查官方更新")
	}
	return path, nil
}

func instanceCommand(ctx context.Context, cli string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.WaitDelay = time.Second
	return cmd
}

func instanceRunning(ctx context.Context, cli string) (bool, error) {
	running, _, err := instanceEndpoint(ctx, cli)
	return running, err
}

func instanceEndpoint(ctx context.Context, cli string) (bool, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := instanceCommand(ctx, cli, "status").Output()
	var status struct {
		Running *bool
		Port    int
	}
	if json.Unmarshal(out, &status) == nil && status.Running != nil {
		// Some releases use a nonzero exit code for an idle daemon.
		var exit *exec.ExitError
		if err == nil || (!*status.Running && errors.As(err, &exit) && exit.ExitCode() > 0) {
			return *status.Running, status.Port, nil
		}
	}
	return false, 0, errors.New("无法确认本地 CS 实例状态，请检查官方 CLI 的 status 输出")
}

func waitForInstance(ctx context.Context, cli string, running bool) (int, error) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if state, port, err := instanceEndpoint(ctx, cli); err == nil && state == running {
			return port, nil
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("等待本地实例状态变化超时，请检查 claude-science logs：%w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Return the port from the same status response that confirmed readiness.
func ensureInstance(ctx context.Context, cli string) (int, error) {
	running, port, err := instanceEndpoint(ctx, cli)
	if err != nil || running {
		return port, err
	}
	err = instanceCommand(ctx, cli, "serve", "--detached", "--no-browser", "--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0").Run()
	if err == nil {
		return waitForInstance(ctx, cli, true)
	}
	// A competing invocation may hold the lock before status is ready.
	grace, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if port, check := waitForInstance(grace, cli, true); check == nil {
		return port, nil
	}
	return 0, fmt.Errorf("启动本地实例失败，请检查 claude-science logs：%w", err)
}

func controlInstance(ctx context.Context, cli, action string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if action == "stop" {
		if running, err := instanceRunning(ctx, cli); err != nil || !running {
			return err
		}
		if err := instanceCommand(ctx, cli, "stop").Run(); err != nil {
			return fmt.Errorf("停止本地实例失败：%w", err)
		}
		_, err := waitForInstance(ctx, cli, false)
		return err
	}
	if _, err := ensureInstance(ctx, cli); err != nil {
		return err
	}
	if action == "launch-local" {
		// The CLI delivers its single-use login link directly to the browser.
		if err := instanceCommand(ctx, cli, "open").Run(); err != nil {
			return fmt.Errorf("本地实例已运行，打开浏览器失败，可重试：%w", err)
		}
	}
	return nil
}

func verifiedInstanceCLI(ctx context.Context, app string, installIfMissing bool) (string, error) {
	if installIfMissing {
		if _, err := os.Lstat(app); errors.Is(err, os.ErrNotExist) {
			if _, err = installMacRelease(ctx, app, "", true); err != nil {
				return "", fmt.Errorf("安装官方 CS 失败：%w", err)
			}
		}
	}
	id, err := identifyApp(app)
	if err != nil {
		return "", err
	}
	if !id.Official {
		return "", errors.New("请先在首页的 Claude Science 一行安装官方签名版本")
	}
	return bundledCLI(app)
}

func localInstanceAction(ctx context.Context, app, action string) error {
	cli, err := verifiedInstanceCLI(ctx, app, action != "stop")
	if err != nil {
		return err
	}
	// This command runs before MyGo's event loop. The official CLI's open
	// command launches the default browser without exposing the login link.
	return controlInstance(ctx, cli, action)
}
