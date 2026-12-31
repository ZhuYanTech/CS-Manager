package science

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostcmd"
	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func registryKeyExists(path string) (bool, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key.Close()
	return true, nil
}

// --status alone can succeed even when the virtual machine platform is absent.
func hostReady(ctx context.Context) (bool, error) {
	ok, err := registryKeyExists(`SYSTEM\CurrentControlSet\Services\vmcompute`)
	if err != nil {
		return false, errors.New("无法检查 Windows 虚拟机平台，请检查系统权限")
	}
	if !ok {
		return false, nil
	}
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err = RunWSL(probe, "--status")
	if probe.Err() != nil {
		return false, errors.New("WSL2 检测超时，请重新检测或检查 Windows 更新")
	}
	return err == nil, nil
}

func systemScript(ctx context.Context, script string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	ps := filepath.Join(dir, "WindowsPowerShell", "v1.0")
	cmd := hostcmd.Command(ctx, filepath.Join(ps, "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "PSModulePath="+filepath.Join(ps, "Modules"))
	return cmd.Run()
}

func setupError(ctx context.Context, err error, message string) error {
	if ctx.Err() != nil {
		return errors.New("准备超时，请检查网络和系统状态后重试")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 3010, 1641:
			return needsRestart
		case 1223:
			return errors.New("已取消 Windows 管理员授权，可稍后重新开始")
		default:
			return fmt.Errorf("%s（代码 0x%08X）", message, uint32(exit.ExitCode()))
		}
	}
	return errors.New(message)
}

// Only fixed Windows feature commands are elevated. Never run distro setup
// as the administrator who answered UAC on behalf of the desktop user.
func enableHost(ctx context.Context) error {
	const script = `$ErrorActionPreference='Stop'
function Enable-CSComponent($file, $arguments) {
  $p = Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) $file) -ArgumentList $arguments -WindowStyle Hidden -Verb RunAs -Wait -PassThru
  if ($p.ExitCode -in 3010,1641) { $script:restart=$true }
  elseif ($p.ExitCode -ne 0) { exit $p.ExitCode }
}
try {
  if (Test-Path (Join-Path ([Environment]::SystemDirectory) 'wsl.exe')) {
    Enable-CSComponent 'wsl.exe' @('--install','--no-distribution')
  } else {
    foreach ($feature in 'Microsoft-Windows-Subsystem-Linux','VirtualMachinePlatform') {
      Enable-CSComponent 'dism.exe' @('/online','/enable-feature',"/featurename:$feature",'/all','/norestart','/quiet')
    }
  }
  if ($script:restart) { exit 3010 }
  exit 0
} catch { if ($_.Exception.NativeErrorCode -eq 1223) { exit 1223 }; exit 1 }`
	const servicing = `SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`
	pending, _ := registryKeyExists(servicing)
	if err := systemScript(ctx, script); err != nil {
		return setupError(ctx, err, "WSL2 启用失败，请检查 Windows 更新和虚拟化设置")
	}
	// Some versions of wsl --install print a restart message but exit 0.
	if now, _ := registryKeyExists(servicing); now && !pending {
		return needsRestart
	}
	return nil
}

func installUbuntu(ctx context.Context, web bool) error {
	if err := wsl.CheckNewName(ctx, RunWSL, DefaultDistro); err != nil {
		return err
	}
	args := []string{"--install", "-d", DefaultDistro, "--no-launch"}
	if web {
		args = append(args, "--web-download")
	} else {
		args = append(args, "--version", "2")
	}
	if _, err := RunWSL(ctx, args...); err != nil {
		return setupError(ctx, err, "Ubuntu 安装失败，请检查网络、虚拟化设置和 WSL 更新")
	}
	return nil
}

// Older Store installations only stage the Appx with --no-launch. Use the
// current account's signed Ubuntu launcher, never a PATH alias or a shell.
const ubuntuLauncher = `$ErrorActionPreference='Stop'
$pkg = Get-AppxPackage -Name 'CanonicalGroupLimited.Ubuntu24.04LTS' | Where-Object { $_.SignatureKind -eq 'Store' } | Select-Object -First 1
if (!$pkg) { exit 2 }
$exe = Join-Path $pkg.InstallLocation 'ubuntu2404.exe'
if (!(Test-Path -LiteralPath $exe)) { exit 2 }
`

func registerUbuntu(ctx context.Context) (bool, error) {
	// Never invoke the launcher over a WSL1 or in-progress registration.
	if err := wsl.CheckNewName(ctx, RunWSL, DefaultDistro); err != nil {
		return false, err
	}
	if err := systemScript(ctx, ubuntuLauncher+`& $exe install --root; exit $LASTEXITCODE`); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 2 {
			return false, nil
		}
		return false, setupError(ctx, err, "Ubuntu 自动注册失败，请检查 WSL2 状态后重试")
	}
	return true, nil
}

func initUbuntu(ctx context.Context, name string, fresh bool) error {
	return wsl.Initialize(ctx, RunWSL, name, fresh, func(ctx context.Context) error {
		return systemScript(ctx, ubuntuLauncher+`& $exe config --default-user csmanager; exit $LASTEXITCODE`)
	})
}

func InstallPinned(ctx context.Context, distro string, before State, progress func(int, string)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	report := InstallReport(progress).advancing()
	upload := func(ctx context.Context, args ...string) ([]byte, error) {
		report.send(CheckScience, "正在获取 Claude Science 安装包")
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
		save: SavePending, restart: func(name string) error { return SavePending("restart\n" + name) },
		ready: hostReady, enable: enableHost, install: installUbuntu, register: registerUbuntu,
		list: func(c context.Context) ([]string, error) { return wsl.List(c, RunWSL) },
		init: initUbuntu,
		deploy: func(c context.Context, d string) error {
			account, err := wsl.Runtime(c, RunWSL, d)
			if err != nil {
				return err
			}
			return wsl.Deploy(c, account.Bind(RunWSL), d, account.Bind(upload))
		},
	}
	message, err := ops.run(ctx, before.WSLStage, distro, report)
	if err == nil && message == installSucceeded {
		report.send(100, message)
	}
	return message, err
}
func StopWindows(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	account, err := wsl.Runtime(ctx, RunWSL, name)
	if err != nil {
		return err
	}
	return wsl.Stop(ctx, account.Bind(RunWSL), name)
}
