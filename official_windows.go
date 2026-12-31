//go:build windows

package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
)

func runWSL(ctx context.Context, args ...string) ([]byte, error) {
	return runWSLWithInput(ctx, nil, args...)
}

func runWSLWithInput(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := managerCommand(ctx, filepath.Join(dir, "wsl.exe"), args...)
	cmd.Stdin = in
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func installedPath() string {
	return "" // Empty selects the default distribution during asynchronous discovery.
}

func localInstallState(app string) (updateState, error) {
	// Keep the full picker and prefer the explicit selection or pending install.
	s, err := checkOfficial(context.Background(), "")
	if s.WSLPending != "" {
		app = s.WSLPending
	}
	if app != "" && slices.Contains(s.WSLLinux, app) {
		s.DetectedPath, s.Installed, s.Running = app, appIdentity{}, false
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

func checkOfficial(ctx context.Context, app string) (updateState, error) {
	return checkWindows(ctx, app, nil)
}

func checkWindows(ctx context.Context, app string, report installReport) (updateState, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	pending, restart, err := pendingSetup(time.Now().Add(-windows.DurationSinceBoot()))
	if err != nil {
		return updateState{WSLStage: "invalid"}, err
	}
	return scanWindows(ctx, app, pending, restart, hostReady, runWSL, report)
}

func localInstanceAction(_ context.Context, path, _ string) error { return launchOriginal(path) }

func launchOriginal(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if path == "" {
		state, err := checkOfficial(ctx, "")
		if err != nil {
			return err
		}
		if len(state.WSL) == 0 {
			return errors.New("未在 WSL2 中发现 Claude Science")
		}
		for _, item := range state.WSL {
			if item.Version == scienceVersion {
				path = item.Distro
				break
			}
		}
		if path == "" {
			return errors.New("请先安装官方 Claude Science " + scienceVersion)
		}
	}
	account, err := wsl.Runtime(ctx, runWSL, path)
	if err != nil {
		return err
	}
	return wsl.Launch(ctx, account.Bind(runWSL), path, openBrowser)
}
func openBrowser(target string) error {
	uri, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, uri, nil, nil, windows.SW_SHOWNORMAL)
}

func installOfficial(ctx context.Context, distro, expected string) (string, error) {
	if expected != "" && expected != scienceVersion {
		return "", errors.New("仅支持官方 Claude Science " + scienceVersion)
	}
	s, err := checkOfficial(ctx, distro)
	if err != nil {
		return "", err
	}
	if s.WSLStage == "restart" {
		return restartMessage, nil
	}
	if s.WSLPending != "" {
		distro = s.WSLPending
	} else if distro == "" {
		distro = s.DetectedPath
	}
	return installPinned(ctx, distro, s, nil)
}

func restoreOfficial(string) (string, error) {
	return "", errors.New("Windows 版暂不提供 WSL 应用回滚")
}
