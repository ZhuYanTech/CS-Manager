# Windows build

[Windows setup and recovery](../../docs/local-workspace.md#windows-环境准备) · [Build and test guide](../../docs/development.md)

Run `make windows` for a Windows x64 build with the WSL2 relay. The target
builds the Linux helper before compiling the Windows executable. The generated
ELF stays out of source control. Plain Go builds without the helper can still
manage the original installation.

The relay carries requests between the Windows host and the selected WSL2
distribution. Run CS Manager on Windows. Sign in to ChatGPT through the host's
official Codex client. No Codex credentials or login are needed inside WSL2.
Windows custom projects use ChatGPT only. Custom API and Magpie catalog checks
are available in settings.

From PowerShell at the repository root, the equivalent commands are

```powershell
$env:CGO_ENABLED = '0'
$env:GOARCH = 'amd64'
$env:GOOS = 'linux'
go build -trimpath -ldflags="-s -w" -o resources/wsl/manager-relay-linux-amd64 ./cmd/manager-relay
if ($LASTEXITCODE) { throw "WSL relay build failed" }
$env:GOOS = 'windows'
go build -trimpath -ldflags="-H=windowsgui" -o cs-manager.exe .
```

## Install Claude Science in WSL2

Start `cs-manager` on Windows or run `.\cs-manager.exe` for a source build.
The **环境准备** page checks WSL2, a registered Linux distribution and
its dependencies, then Claude Science. Select an existing Ubuntu or Debian
distribution with a regular default user or use Ubuntu 24.04. Click **开始准备**
to install missing components. Only Windows feature setup requests elevation.
If Windows requires a reboot, reopen CS Manager with the same Windows account.

CS Manager registers Ubuntu in the background and rechecks registration on
retry. It uses the default ordinary user when available. For an uninitialized
Ubuntu with a standard name such as `Ubuntu` or `Ubuntu-24.04`, it creates a
password-locked `csmanager` account without sudo privileges. You do not need
to open a terminal or enter a username or password. Existing distributions
keep their default user. Both launch modes can select the managed account
explicitly if the default is root or unavailable. CS Manager stops if it
finds an unrelated account or home directory with the same name.

After confirmation, Windows looks for Anthropic's original `operon-linux-x64`
for **0.1.76** (build `806773b6`) locally. If needed, it retrieves the parts
from `@zhuyan-tech/cs-runtime@0.1.76-linux-x64.1` without an npm sign-in.
If npm is unreachable, the manager can use Anthropic's fixed download URL.
For [offline installation](../../docs/local-workspace.md#原包校验与离线安装),
place the original file in `%APPDATA%\CS Manager\archives\0.1.76-806773b6\`
on the Windows host.

Windows verifies the file and streams it into WSL2 over standard input. The
Linux installer checks its SHA-256 again before installing it at
`~/.local/share/cs-manager/bin/claude-science`. A checksum failure stops installation.

After installation, select **系统配置** in the top bar. Under
**模型配置 → ChatGPT**, click **测试连接** to fetch the model catalog.
Choose a model and click **设为首选**. Switch to **自定义模式**, select the
WSL2 distribution containing Claude Science and click **启动自定义模式**.
**原生模式** uses Claude Science's own sign-in.
