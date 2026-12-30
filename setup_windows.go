package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
)

// Only the fixed Microsoft feature-install command requests elevation. Distro
// registration and the CS workspace stay with the interactive Windows account.
func enableHost(ctx context.Context) error {
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	ps := filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")
	const script = `$ErrorActionPreference='Stop'; try { $p=Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'wsl.exe') -ArgumentList '--install','--no-distribution' -Verb RunAs -Wait -PassThru; exit $p.ExitCode } catch { if ($_.Exception.NativeErrorCode -eq 1223) { exit 1223 }; exit 1 }`
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Run(); e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			switch exit.ExitCode() {
			case 3010:
				return needsRestart
			case 1223:
				return errors.New("已取消 Windows 管理员授权，可稍后重新开始")
			}
		}
		return errors.New("Windows 未完成 WSL 安装。请确认系统支持 WSL2、虚拟化已开启且允许管理员授权，再重试")
	}
	return nil
}

func installUbuntu(ctx context.Context) error {
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "wsl.exe"), "--install", "-d", defaultDistro, "--no-launch")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		var ex *exec.ExitError
		if errors.As(err, &ex) && ex.ExitCode() == 3010 {
			return needsRestart
		}
		return errors.New("Ubuntu 安装未完成，请检查网络、系统更新和虚拟化设置，重启后可继续")
	}
	return nil
}
func initUbuntu(ctx context.Context, name string) error {
	names, err := wsl.List(ctx, runWSL)
	if err != nil || !slices.Contains(names, name) {
		return errors.New("未找到选定的 WSL2 发行版")
	}
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	// Spawn with a visible console and inherited console handles so Ubuntu OOBE can prompt.
	// os/exec substitutes NUL for nil stdio. Start-Process supplies console defaults.
	ps := filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")
	script := `$ErrorActionPreference='Stop'; $q='"'+$env:CS_MANAGER_INIT_DISTRO+'"';$p=Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'wsl.exe') -ArgumentList ('-d '+$q+' --exec /bin/true') -PassThru -Wait;exit $p.ExitCode`
	if name != defaultDistro {
		return errors.New("请在该发行版的终端中完成普通 Linux 用户初始化，再继续部署")
	}
	child := exec.CommandContext(ctx, ps, "-NoProfile", "-Command", script)
	child.Env = append(child.Environ(), "CS_MANAGER_INIT_DISTRO="+defaultDistro)
	child.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := child.Run(); err != nil {
		return errors.New("Ubuntu 用户初始化尚未完成，请在 Ubuntu 窗口完成后重试")
	}
	return nil
}

func setupWindows(stage, distro string, progress func(string)) (string, error) {
	return installPinned(context.Background(), distro, updateState{WSLStage: stage}, func(_ int, detail string) { progress(detail) })
}

func installPinned(ctx context.Context, distro string, before updateState, progress func(int, string)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	report := installReport(progress)
	upload := func(ctx context.Context, args ...string) ([]byte, error) {
		f, err := os.CreateTemp("", "cs-manager-linux-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if err := stageLinux(ctx, f, report); err != nil {
			return nil, err
		}
		if _, err := f.Seek(0, 0); err != nil {
			return nil, err
		}
		report.send(85, "正在将官方安装包传入 WSL2")
		// WSL must read the unchanged binary stream over stdin, never use a
		// Windows file path or a user-provided value inside the shell script.
		out, err := runWSLWithInput(ctx, f, args...)
		if err == nil {
			report.send(95, "正在检查 WSL2 安装状态")
		}
		return out, err
	}
	ops := setupSteps{
		save: savePending, enable: enableHost, install: installUbuntu,
		ready: func(c context.Context) bool { _, err := runWSL(c, "--status"); return err == nil },
		list:  func(c context.Context) ([]string, error) { return wsl.List(c, runWSL) },
		init:  initUbuntu, deploy: func(c context.Context, d string) error { return wsl.Deploy(c, runWSL, d, upload) },
	}
	step := 0
	message, err := ops.run(ctx, before.WSLStage, distro, func(text string) {
		step += 2
		report.send(step, text)
	})
	if err == nil && message == installSucceeded {
		report.send(100, message)
	}
	return message, err
}
func stopWindows(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return wsl.Stop(ctx, runWSL, name)
}
