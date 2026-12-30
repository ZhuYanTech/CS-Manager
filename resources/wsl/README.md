# Windows build

Run `make windows` for a Windows x64 build with the WSL2 relay. The target
builds the Linux helper before compiling the Windows executable. The generated
ELF stays out of source control. Plain Go builds without the helper can still
manage the original installation.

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
