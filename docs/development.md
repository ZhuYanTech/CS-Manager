# 开发与验证

[使用说明](../README.md) · [构建与验证](#构建与验证) · [本机专项测试](#在本机复测) · [发布流程](releasing.md)

## 从哪里开始改

根目录的 [main.go](../main.go) 只嵌入 [VERSION](../VERSION) 并调用 `desktop.Run`。带参数时可分派到命令行，无参数时启动 MyGo 桌面窗口。仓库根目录仍是 `go build .` 的构建目标。

| 要改的行为 | 代码位置 | 职责 |
| --- | --- | --- |
| 窗口、导航、模型选择、准备页 | [internal/desktop](../internal/desktop/) | 处理交互、展示检测结果和进度，调用后台操作 |
| 安装、校验、启动 Claude Science | [internal/science](../internal/science/) | 命令行、固定版本、安装包、系统检测和安装流程 |
| 更新 CS Manager | [internal/selfupdate](../internal/selfupdate/) · [npm](../npm/) | 图形界面的 npm 更新和重启校验。npm 启动脚本另负责 `self-update` |
| Windows 环境准备 | [internal/wsl](../internal/wsl/) · [internal/hostcmd](../internal/hostcmd/) | 发行版注册、用户与依赖检查，Windows 后台命令的窗口设置 |
| Windows 和 WSL2 通信 | [internal/hostrelay](../internal/hostrelay/) · [cmd/manager-relay](../cmd/manager-relay/) | Windows 主机和 Linux 子进程两端的请求转发 |
| 自定义项目运行和停止 | [internal/macworkspace](../internal/macworkspace/) · [internal/linuxworkspace](../internal/linuxworkspace/) | 运行组件、独立数据目录、后台进程和会话。WSL2 使用 Linux 实现 |
| 模型接入 | [internal/chatgpt](../internal/chatgpt/) · [internal/localmodel](../internal/localmodel/) · [internal/magpie](../internal/magpie/) | 订阅、接口适配、模型目录和网关识别 |
| 图标和工作区资源 | [resources](../resources/) · [resources/workspace](../resources/workspace/) · [internal/workspaceassets](../internal/workspaceassets/) | 源文件与 `go:embed` 放在一起，原版资源检查在 `workspaceassets` |
| 平台工具和共用校验 | [linuxcs](../internal/linuxcs/) · [linuxrelease](../internal/linuxrelease/) · [macpublish](../internal/macpublish/) · [ownedfile](../internal/ownedfile/) · [versions](../internal/versions/) | Linux 运行与原包处理、Mac 应用发布、文件归属和版本比较 |

**以 Windows 准备页为例**，先看 [setup_view.go](../internal/desktop/setup_view.go) 的按钮和状态，再看 [setup_scan.go](../internal/science/setup_scan.go) 的检测、[setup_flow.go](../internal/science/setup_flow.go) 的步骤与重试，最后看 [setup_windows.go](../internal/science/setup_windows.go) 如何调用系统。扫描决定下一步，只有用户确认或已有续装记录才开始安装。新增阶段时同时覆盖首次扫描、中断恢复和完成后的复检。

后续新增代码时，窗口交互和提示文案放在 `desktop`，系统操作放在相应的后台包。平台专属实现使用 `_darwin.go`、`_windows.go` 或 `_linux.go` 后缀，测试文件紧邻实现。图标、脚本和转发程序从 [resources](../resources/) 嵌入，构建产物放在 `dist/` 或 `npm/assets/`。

## 构建与验证

使用 [go.mod](../go.mod) 指定的 Go 版本和 Node.js 20 或更高版本。发布脚本还会用到 jq。完整三平台打包在 Apple Silicon Mac 上进行，需安装 Xcode 命令行工具。下面命令在仓库根目录执行。

```sh
go run . --version
go tool mygo vet ./internal/desktop
make test
```

`make test` 依次运行 Node 测试、`go test -race ./...` 和 `go vet ./...`。单元测试与被测代码同包存放。根目录没有单元测试，仅运行 `go test .` 会漏掉所有子包。修改某个模块时，可先运行 `go test ./internal/science ./internal/desktop`。

| 目标 | 命令 | 产物 |
| --- | --- | --- |
| Mac 应用 | `make build` | `dist/CS Manager.app` |
| Windows x64 | `make windows` | `npm/assets/cs-manager-win32-x64.exe`，先编译并嵌入 Linux 转发程序 |
| 三平台分发文件 | `make package` | `npm/assets/` 下的 Mac ZIP、Windows EXE 和 Linux 可执行文件 |

Windows 上的原生构建参见 [PowerShell 命令](../resources/wsl/README.md)。直接 `go build .` 可以验证入口，Windows 分发版需要用 `make windows` 或对应的两步命令，确保包含 WSL2 转发程序。

在干净的工作区检查 npm 包。`npm pack` 会检查版本号、架构和内嵌转发程序，以下流程只在本地打包和测试。

```sh
make package
(cd npm && npm pack --pack-destination ../dist)
CS_MANAGER_TARBALL="$PWD/dist/zhuyan-tech-cs-manager-$(cat VERSION).tgz" node --test npm/test/*.test.js
```

在 Mac 上可以额外检查 Windows、Linux 测试文件是否编译通过。`-exec=/usr/bin/true` 跳过实际运行，平台行为仍需在对应系统验证。

```sh
for os in windows linux; do
  GOOS="$os" GOARCH=amd64 CGO_ENABLED=0 go test -exec=/usr/bin/true ./... || exit 1
  GOOS="$os" GOARCH=amd64 CGO_ENABLED=0 go vet ./... || exit 1
done
```

## 在本机复测

请在仓库根目录运行。常规测试使用模拟账号或模型目录。下列专项测试按需运行。带 `CS_TEST_` 或 `CS_MANAGER_E2E` 的用例需要相应的本机资源，未设置时会跳过。检查结果时请区分 `PASS` 和 `SKIP`。

### 验证分片与离线安装

以下步骤供维护原包时使用。分片不纳入 Git，也不随管理器构建或重复发布。`@zhuyan-tech/cs-runtime` 的三个固定版本分别存放以下文件，每片最多 48 MiB。

| 版本 | 平台 | 分片 |
| --- | --- | --- |
| `0.1.76-darwin-arm64.1` | macOS arm64 | `00.part`、`01.part` |
| `0.1.76-darwin-arm64.2` | macOS arm64 | `02.part` 至 `04.part` |
| `0.1.76-linux-x64.1` | Linux x64、Windows WSL2 | `00.part` 至 `03.part` |

将两份完整原包放入同一目录，用实际路径替换示例中的原包目录和新输出目录。第一条命令拆分原包并核对长度和 SHA-256。已有离线分片时可跳过，用分片根目录替换 `npm/assets/runtime`。第二条命令生成三个独立的静态包。

```sh
node npm/scripts/runtime.js /path/to/0.1.76-806773b6
node npm/scripts/pack-runtime.js npm/assets/runtime /path/to/new-output
```

分片位于 `npm/assets/runtime` 时，可单独验证分片并在临时目录测试 Mac 应用安装或 Linux 原包重建。缺少分片时安装测试会跳过。Windows 使用相同的 Linux 原包，无需更改 WSL2 配置。

```sh
node -e "require('./npm/scripts/runtime.js').verifyRuntime('npm/assets/runtime')"
go test -count=1 -v -run '^TestInstall160BundledOffline' ./internal/science
```

还可将 `CS_TEST_RUNTIME_DIR` 指向上一步新生成的三个 `.tgz` 所在目录。测试通过本地 HTTP 服务模拟分片下载，重组 Mac 和 Linux 原包，逐一检查大小与 SHA-256。

```sh
CS_TEST_RUNTIME_DIR=/path/to/new-output go test -count=1 -v ./internal/science -run '^TestPackedNPMRuntime$'
```

### 已安装的模型来源

在 macOS 和 Linux 上按需选择以下命令。检测 ChatGPT 目录需要主机上的官方 Codex 已使用 ChatGPT 账号登录，检测 Magpie 需要网关正在运行。

```sh
# 读取本机 Magpie 公开状态和匿名模型目录
CS_TEST_MAGPIE_CATALOG=1 go test -count=1 -v ./internal/magpie -run '^TestInstalledGateway$'
# 读取 ChatGPT 登录状态、模型目录和额度
CS_TEST_CHATGPT_CATALOG=1 go test -count=1 -v ./internal/chatgpt -run '^TestInstalledCatalog$'
# 仅 macOS，验证应用安装与签名
CS_TEST_CHATGPT_INSTALL=1 go test -count=1 -v ./internal/chatgpt -run '^TestInstalledChatGPT$'
```

Windows 用户在主机的 PowerShell 中检查本机 ChatGPT 模型目录。

```powershell
$env:CS_TEST_CHATGPT_CATALOG = '1'
try {
    go test -count=1 -v ./internal/chatgpt -run '^TestInstalledCatalog$'
} finally {
    Remove-Item Env:CS_TEST_CHATGPT_CATALOG
}
```

### Linux 自定义后台与 WSL2 转发程序

GitHub Actions 仅在定时任务中运行以下两项原包测试。本机复测请在已启用沙盒的 Linux x64 系统上以普通用户运行。示例使用管理器默认安装路径，可改为官方 0.1.76 程序的绝对路径。

```sh
make wsl-relay
CS_TEST_PINNED_LINUX="${XDG_DATA_HOME:-$HOME/.local/share}/cs-manager/bin/claude-science" \
  CS_TEST_WSL_RELAY="$PWD/resources/wsl/manager-relay-linux-amd64" \
  go test -count=1 -v ./internal/linuxworkspace -run '^TestPinned(Linux|WSL)Session$'
```

两项测试在临时用户目录启动官方程序的独立副本，检查未授权访问、一次性链接、模拟模型目录与停止流程。转发测试使用 Windows 包内同款 Linux 程序，未覆盖 Windows 主机的签名校验、真实登录和 `wsl.exe` 启动流程。

### Mac 桌面窗口

在 Apple Silicon Mac 的桌面会话中运行。测试在私有临时目录构建带 `e2e` 标签的 Manager，使用隔离的用户目录、自动化套接字和合成模型服务。常规 `make build` 不包含自动化插件。

窗口测试结束或按 Ctrl+C 中断时，测试程序会等待其启动的后台退出，注销测试应用并删除临时目录。无法确认进程退出时，会报告保留的路径。需要留存截图和 `validation.json` 时，添加环境变量 `CS_MANAGER_E2E_KEEP_EVIDENCE=1`，测试会打印单独的证据目录。

```sh
CS_MANAGER_E2E=catalog go test -count=1 -v ./tests/managere2e
CS_MANAGER_E2E=compact CS_MANAGER_E2E_INSPECT_INSTALLED=1 go test -count=1 -v ./tests/managere2e
```

以上两项通过模拟订阅和本机网关验证模型来源切换和连接检测，不访问本机 ChatGPT 账号。另使用本机测试服务验证目录请求，覆盖匿名访问、错误密钥、两种鉴权方式、密钥遮罩以及更换地址时清空密钥。`compact` 使用紧凑深色窗口。设置 `CS_MANAGER_E2E_INSPECT_INSTALLED=1` 会读取本机安装及签名。

### Mac 原版 Projects 与启动入口

`full` 和 `entries` 需要已安装且签名匹配的官方 0.1.76。默认从 `/Applications/Claude Science.app` 读取，也可以用 `CS_MANAGER_E2E_SOURCE` 指定应用路径。这两项测试只允许向模拟模型服务发送获取目录的 GET 请求，不输入提示或发送对话。

```sh
CS_MANAGER_E2E=full go test -count=1 -v ./tests/managere2e
CS_MANAGER_E2E=entries go test -count=1 -v ./tests/managere2e
```

- `full` 进入原版 Projects 的示例项目，使用原生菜单切换两个测试模型，检查只读文件夹授权范围，再重启后台核对授权和默认模型是否保留。
- `entries` 验证 APP 和网页端复用同一后台、旧运行组件更新、重复打开、配置草稿和停止后台。测试在交给系统浏览器之前截获一次性链接，不会打开浏览器。
- `download` 使用模拟文件验证下载内容、重名编号和跨来源重定向拦截，无需安装 Claude Science。指定 `CS_MANAGER_E2E_SOURCE` 后，测试改用 0.1.76 的前端下载接口，并检查本地测试服务收到的会话凭据。

```sh
CS_MANAGER_E2E=download go test -count=1 -v ./tests/managere2e
CS_MANAGER_E2E=download CS_MANAGER_E2E_SOURCE="/Applications/Claude Science.app" go test -count=1 -v ./tests/managere2e
```

### Mac 原版资源、登录与后台重启

需要已安装的官方 0.1.76。第一条检查原版资源和内置登录流程，使用测试数据验证授权码交接。第二条在独立临时目录中用模拟模型目录启动两次后台，检查项目密钥、模型选择和会话是否保留。不会使用个人项目目录。

```sh
CS_TEST_PINNED_OFFICIAL=1 go test -count=1 -v ./internal/workspaceassets -run '^TestPinned(Official|NativeSignIn)$'
CS_TEST_MANAGER_RESTART=1 go test -count=1 -v ./internal/macworkspace -run '^TestManagerPrivateKeyColdRestart$'
```

### Mac 上的 Modal 沙箱

需要官方 0.1.76 和已安装的 Modal 计算环境。测试在临时工作区复制该环境，运行官方辅助进程。未隔离时应在读取凭据前退出，隔离后应到达认证步骤并因输入为空退出。测试还会检查普通分析进程的只读目录授权不会传给云计算进程。整个过程不传入令牌，不提交云任务。

```sh
CS_TEST_MODAL_ENV="$HOME/Library/Application Support/CS Manager/escape-workspace/home/.claude-science/conda/envs/compute-provider-modal" \
  go test -count=1 -v -run '^TestManagerModalSandbox$' ./internal/macworkspace
```

### Mac 离线安装

可用已保留的官方 arm64 原包在临时目录验证离线安装。测试模拟清单不可用，检查应用签名和版本，不启动应用。

```sh
CS_TEST_SIGNED_ARCHIVE="$HOME/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip" \
  go test -count=1 -v -run '^TestOfficialArchiveOfflineInstall$' ./internal/science
```

也可用同一份原包从首页验证「一键安装」。该用例将安装目标设为临时目录，模拟官方清单不可用，验证安装结果与再次检测。

```sh
CS_TEST_SIGNED_ARCHIVE="$HOME/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip" \
  CS_MANAGER_E2E=install go test -count=1 -v ./tests/managere2e
```
