# Windows build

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
go build -trimpath -o cs-manager.exe .
```

## Install Claude Science in WSL2

The npm launcher sets `CS_MANAGER_ASSETS` automatically. For a source build,
run these commands from the repository root to use the same offline files.

```powershell
$env:CS_MANAGER_ASSETS = (Resolve-Path .\npm\assets).Path
.\cs-manager.exe
```

Select an Ubuntu or Debian WSL2 distribution with a regular default user.
Click **一键安装** to install or **一键更新** to upgrade an older release.
If needed, follow the prompts to enable WSL2, restart Windows and create
the Ubuntu user. Windows features, the distribution and missing Linux packages
may require a network connection.

CS Manager assembles Anthropic's original `operon-linux-x64` for **0.1.76**
(build `806773b6`) from `npm/assets/runtime/linux-x64/*.part`. It checks the
file on Windows, streams it into WSL2 over standard input and checks its SHA-256
again before installing it at `~/.local/share/cs-manager/bin/claude-science`.
The [offline installation guide](../../docs/local-workspace.md#原包校验与离线安装)
lists the original file, checksum and host archive location for standalone builds.

After installation, select **自定义模式** on the home page. Open the gear →
**模型配置 → ChatGPT** and click **测试连接** to fetch the model catalog.
Choose the preferred model, return home and click **启动自定义模式**.
**原生模式** uses Claude Science's own sign-in.
