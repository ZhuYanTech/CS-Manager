package chatgpt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

var (
	ErrNotInstalled = errors.New("未找到 Windows 版 ChatGPT 或 Codex。请在 Windows 中安装官方 Codex 并使用 ChatGPT 账号登录。")
	ErrUnverified   = errors.New("无法验证 Windows 版 Codex 的 OpenAI 签名，请更新官方应用或重新安装 Codex。")
)

func knownFolder(id *windows.KNOWNFOLDERID) string {
	path, _ := windows.KnownFolderPath(id, 0)
	return path
}

// Run under the interactive Windows account, including when Science runs in
// WSL. Let Codex find its default login itself. Do not forward WSL variables,
// shell customizations, credentials, API endpoints or a custom CODEX_HOME.
func configureCommand(cmd *exec.Cmd, home, dir string) {
	system, _ := windows.GetSystemDirectory()
	root, _ := windows.GetWindowsDirectory()
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = []string{
		"USERPROFILE=" + home, "HOME=" + home, "TEMP=" + dir, "TMP=" + dir,
		"SystemRoot=" + root, "WINDIR=" + root, "PATH=" + system,
		"APPDATA=" + knownFolder(windows.FOLDERID_RoamingAppData),
		"LOCALAPPDATA=" + knownFolder(windows.FOLDERID_LocalAppData),
	}
}

// Use the system PowerShell with its built-in modules only. The scripts are
// constants. Executable paths are literal data, never part of a command line.
func systemProbe(ctx context.Context, script string) *exec.Cmd {
	system, err := windows.GetSystemDirectory()
	if err != nil || !filepath.IsAbs(system) {
		return nil
	}
	ps := filepath.Join(system, "WindowsPowerShell", "v1.0")
	cmd := exec.CommandContext(ctx, filepath.Join(ps, "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	configureCommand(cmd, knownFolder(windows.FOLDERID_Profile), os.TempDir())
	cmd.Dir = system
	cmd.Env = append(cmd.Env, "PSModulePath="+filepath.Join(ps, "Modules"))
	return cmd
}

func openAISignature(ctx context.Context, path string) bool {
	const verify = `$ErrorActionPreference='Stop'
$s = Microsoft.PowerShell.Security\Get-AuthenticodeSignature -LiteralPath $env:CS_CODEX_FILE
if ($s.Status -ne 'Valid' -or !$s.SignerCertificate) { exit 1 }
$publisher = $s.SignerCertificate.GetNameInfo([System.Security.Cryptography.X509Certificates.X509NameType]::SimpleName, $false)
if ($publisher -ne 'OpenAI OpCo, LLC') { exit 1 }
exit 0`
	cmd := systemProbe(ctx, verify)
	if cmd == nil {
		return false
	}
	cmd.Env = append(cmd.Env, "CS_CODEX_FILE="+path)
	return cmd.Run() == nil
}

func storeApps(ctx context.Context) []string {
	const installed = `[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false)
foreach ($name in 'OpenAI.Codex','OpenAI.ChatGPT-Desktop') {
  foreach ($app in (Appx\Get-AppxPackage -Name $name)) {
    if ($app.InstallLocation) { [Console]::WriteLine($app.InstallLocation) }
  }
}`
	cmd := systemProbe(ctx, installed)
	if cmd == nil {
		return nil
	}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' || r == '\r' })
}

// Both current and older official installers use junctions. Resolve them
// before verification and execute the exact file that passed verification.
func localWindowsPath(p string) bool {
	return filepath.IsAbs(p) && len(filepath.VolumeName(p)) == 2 && filepath.Clean(p) == p
}

func windowsCandidates(home, local, roaming, programs string) []string {
	var paths []string
	add := func(root string, names ...string) {
		if localWindowsPath(root) {
			paths = append(paths, filepath.Join(append([]string{root}, names...)...))
		}
	}
	add(local, `Programs\OpenAI\Codex\bin\codex.exe`)
	add(home, `.codex\packages\standalone\current\bin\codex.exe`)
	add(home, `.codex\packages\standalone\current\codex.exe`)
	add(programs, `OpenAI\Codex\bin\codex.exe`)
	for _, app := range []string{"ChatGPT", "Codex"} {
		for _, bin := range []string{`codex.exe`, `codex-cli\bin\codex.exe`} {
			add(local, "Programs", app, "resources", bin)
			add(programs, app, "resources", bin)
		}
	}
	// Never execute the npm shim, a script, or an arbitrary PATH entry.
	for _, prefix := range []struct{ dir, sub string }{{roaming, "npm"}, {programs, "nodejs"}} {
		for _, pkg := range []string{`codex\node_modules\@openai\codex-win32-x64`, "codex-win32-x64", "codex"} {
			for _, bin := range []string{"bin", "codex"} {
				add(prefix.dir, prefix.sub, `node_modules\@openai`, pkg, `vendor\x86_64-pc-windows-msvc`, bin, "codex.exe")
			}
		}
	}
	return paths
}

func Find(ctx context.Context, _ []string) (string, error) {
	paths := windowsCandidates(knownFolder(windows.FOLDERID_Profile), knownFolder(windows.FOLDERID_LocalAppData),
		knownFolder(windows.FOLDERID_RoamingAppData), knownFolder(windows.FOLDERID_ProgramFiles))
	return findWindows(ctx, paths, func() []string { return storeApps(ctx) }, openAISignature)
}

func findWindows(ctx context.Context, paths []string, apps func() []string, verify func(context.Context, string) bool) (string, error) {
	result := ErrNotInstalled
	seen := make(map[string]bool)
	for phase := 0; phase < 2; phase++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if phase == 1 {
			paths = nil
			for _, dir := range apps() {
				if localWindowsPath(dir) {
					for _, bin := range []string{`codex.exe`, `codex-cli\bin\codex.exe`, `codex-cli\codex.exe`} {
						paths = append(paths, filepath.Join(dir, "app", "resources", bin))
					}
				}
			}
		}
		for _, path := range paths {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if !localWindowsPath(path) || !strings.EqualFold(filepath.Base(path), "codex.exe") {
				continue
			}
			st, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			result = ErrUnverified
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil || !localWindowsPath(resolved) || !strings.EqualFold(filepath.Base(resolved), "codex.exe") || seen[strings.ToLower(resolved)] {
				continue
			}
			seen[strings.ToLower(resolved)] = true
			if verify(ctx, resolved) {
				return resolved, nil
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", result
}
