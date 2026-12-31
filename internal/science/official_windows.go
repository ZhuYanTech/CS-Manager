//go:build windows

package science

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostcmd"
	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
)

func RunWSL(ctx context.Context, args ...string) ([]byte, error) {
	return runWSLWithInput(ctx, nil, args...)
}

func runWSLWithInput(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := hostcmd.Command(ctx, filepath.Join(dir, "wsl.exe"), args...)
	cmd.Stdin = in
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func InstalledPath() string {
	return "" // Empty selects the default distribution during asynchronous discovery.
}

func LocalInstallState(app string) (State, error) {
	// Keep the full picker and prefer the explicit selection or pending install.
	s, err := CheckOfficial(context.Background(), "")
	if s.WSLPending != "" {
		app = s.WSLPending
	}
	if app != "" && slices.Contains(s.WSLLinux, app) {
		s.DetectedPath, s.Installed, s.Running = app, Identity{}, false
		for _, item := range s.WSL {
			if item.Distro == app {
				s.Installed.Version = item.Version
				s.Running = item.Running != nil && *item.Running
				break
			}
		}
	}
	return s, err
}

func CheckOfficial(ctx context.Context, app string) (State, error) {
	return CheckWindows(ctx, app, nil)
}

func CheckWindows(ctx context.Context, app string, report InstallReport) (State, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	pending, restart, err := pendingSetup(time.Now().Add(-windows.DurationSinceBoot()))
	if err != nil {
		return State{WSLStage: "invalid"}, err
	}
	return ScanWindows(ctx, app, pending, restart, hostReady, RunWSL, report)
}

func localInstanceAction(_ context.Context, path, _ string) error { return LaunchOriginal(path) }

func LaunchOriginal(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if path == "" {
		state, err := CheckOfficial(ctx, "")
		if err != nil {
			return err
		}
		if len(state.WSL) == 0 {
			return errors.New("未在 WSL2 中发现 Claude Science")
		}
		for _, item := range state.WSL {
			if item.Version == Version {
				path = item.Distro
				break
			}
		}
		if path == "" {
			return errors.New("请先安装官方 Claude Science " + Version)
		}
	}
	account, err := wsl.Runtime(ctx, RunWSL, path)
	if err != nil {
		return err
	}
	return wsl.Launch(ctx, account.Bind(RunWSL), path, OpenBrowser)
}
func OpenBrowser(target string) error {
	uri, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, uri, nil, nil, windows.SW_SHOWNORMAL)
}

func InstallOfficial(ctx context.Context, distro, expected string) (string, error) {
	if expected != "" && expected != Version {
		return "", errors.New("仅支持官方 Claude Science " + Version)
	}
	s, err := CheckOfficial(ctx, distro)
	if err != nil {
		return "", err
	}
	if s.WSLStage == "restart" {
		return RestartMessage, nil
	}
	if s.WSLPending != "" {
		distro = s.WSLPending
	} else if distro == "" {
		distro = s.DetectedPath
	}
	return InstallPinned(ctx, distro, s, nil)
}

func RestoreOfficial(string) (string, error) {
	return "", errors.New("Windows 版暂不提供 WSL 应用回滚")
}
