//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
)

var noChannel = errors.New("Windows 尚未配置 Claude Science 官方更新源。")

func runWSL(ctx context.Context, args ...string) ([]byte, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "wsl.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// detectedWSL provides the picker with every installation, default distro first.
func detectedWSL(ctx context.Context, distro string) ([]wsl.Installation, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	found, err := wsl.Detect(ctx, runWSL, distro)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return found, err
}

func installedPath() string {
	return "" // Empty selects the default distribution during asynchronous discovery.
}

func checkOfficial(ctx context.Context, app string) (updateState, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s := updateState{}
	var err error
	s.WSLPending, err = pendingDistro()
	if err != nil {
		return s, err
	}
	probeCtx, stop := context.WithTimeout(ctx, time.Minute)
	names, found, scanErr := wsl.Scan(probeCtx, runWSL, app)
	stop()
	s.WSLLinux = names
	if len(names) == 0 {
		_, statusErr := runWSL(ctx, "--status")
		switch {
		case ctx.Err() != nil:
			return s, ctx.Err()
		case statusErr != nil:
			s.WSLStage = "enable"
			if s.WSLPending != "" {
				s.WSLStage = "restart"
			}
		default:
			s.WSLStage = "distro"
		}
		return s, nil
	}
	if scanErr != nil {
		return s, scanErr
	}
	s.WSLStage = "available"
	if len(found) == 0 {
		s.DetectedPath = names[0]
		return s, nil
	}
	s.DetectedPath = found[0].Distro
	s.Installed = appIdentity{Version: found[0].Version}
	for _, i := range found {
		active, _ := wsl.Running(ctx, runWSL, i.Distro)
		s.WSL = append(s.WSL, runtimeInstall{i.Distro, i.Version, active})
		if i.Distro == s.DetectedPath && active != nil {
			s.Running = *active
		}
	}
	return s, nil
}

func localInstanceAction(_ context.Context, path, _ string) error { return launchOriginal(path) }

func launchOriginal(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if path == "" {
		found, err := detectedWSL(ctx, "")
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return errors.New("未在 WSL2 中发现 Claude Science")
		}
		path = found[0].Distro
	}
	return wsl.Launch(ctx, runWSL, path, openBrowser)
}
func openBrowser(target string) error {
	uri, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, uri, nil, nil, windows.SW_SHOWNORMAL)
}

func installOfficial(context.Context, string, string) (string, error) { return "", noChannel }
func restoreOfficial(string) (string, error)                          { return "", noChannel }
