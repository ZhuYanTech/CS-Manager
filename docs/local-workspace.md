# 模型配置与原版项目

## 选择入口

「工作区」指 Claude Science 的 Projects 界面及其本机项目数据。配置模型前无需创建工作区，也可以先测速，稍后再安装 Claude Science。

| 平台（CS Manager 1.5.6） | 进入模型配置 | 自定义模式可用来源 | 打开项目 |
| --- | --- | --- | --- |
| macOS · Apple Silicon | 右上角齿轮 →「模型配置」 | ChatGPT、自定义 API、Magpie | APP 或浏览器 |
| Windows x64 | 侧栏 →「模型配置」 | Windows 主机的 ChatGPT | 默认浏览器，后台在所选 WSL2 发行版运行 |
| Linux x64 | 侧栏 →「模型配置」 | 当前 Linux 用户的 ChatGPT | 默认浏览器，需要桌面会话 |

三端都能配置和检测自定义 API、Magpie 与 ChatGPT。Windows 和 Linux 当前仅支持将 ChatGPT 接入自定义项目。

[Anthropic 的迁移说明](https://claude.com/docs/claude-science/overview)和[已保存工作转移入口](https://claude.ai/move-claude-science)由官方维护。CS Manager 不会自动搬迁项目或更改 Claude 的模型与账号。原生模式保留官方登录和访问权限检查。

## 自定义模式

自定义模式需要校验通过的官方 Claude Science 0.1.76。无需登录 Claude，不使用 Claude 账号的云端权益。所选模型服务可能要求自己的 API Key 或已有登录。

### Windows 与 Linux

1. 按[安装和使用步骤](../README.md#linux-与-windows)安装官方 Linux x64 程序。Windows 用户先选择已安装 Science 的 WSL2 发行版。
2. 在**运行管理器的主机**上，确认官方 Codex 可以使用已有的 ChatGPT 登录。Windows 用户无需在 WSL2 安装或登录 Codex。仅登录网页版 ChatGPT 或设置 API Key 无法提供订阅登录。
3. 进入「模型配置」→「ChatGPT」。点「测试连接」刷新账号和目录，选模型及可用的推理强度，点「设为首选」。返回首页，点「启动自定义模式」。
4. 使用期间保持管理器运行。关闭浏览器后，点「重新打开」可继续使用当前后台。要更换首选模型或发行版，请等任务完成后点「停止自定义后台」，再重新启动。

「在浏览器中打开 CS」（Windows）和「打开浏览器工作区」（Linux）保留官方登录。使用订阅模型时请选择「启动自定义模式」。

### macOS

首页「原生模式」打开官方应用或网页端。要使用已迁入 Claude 的 Science，点齿轮 →「安装管理」→「打开 Claude」。使用自定义模型请按下面的步骤操作。

1. 确认「安装管理」中选中了官方签名的 Claude Science 0.1.76。未安装时在首页点「一键安装」。已安装其他版本时，可点「选择应用…」指定保留的 0.1.76。
2. 点齿轮 →「模型配置」。自定义 API 在「模型库」里添加并保存，多个模型可用星标「设为首选」。Magpie 和 ChatGPT 各有单独的选项卡，选定模型后点「设为首选」。使用原有本机 Anthropic Messages 服务也可从齿轮 →「本机服务」获取目录并选择模型。
3. 返回首页选择「自定义模式」，点「启动 APP」或「启动网页端」。首次启动需要验证官方应用并在专用目录内准备运行组件，原安装包保持不变。APP 和网页端共用同一个自定义后台，已运行时可点「返回 APP」或「打开网页端」继续工作。
4. 在 Projects 中打开已有项目。可在输入区的模型菜单中切换当前服务提供的模型。更换服务来源前先保存工作，等任务结束后点「停止后台」，再修改配置并重新启动。重新打开运行中的网页端会沿用当前后台的配置。

### 模型来源与工具

ChatGPT 通过主机上的 Codex 接收文字、图片和结构化工具请求。Claude Science 负责工具授权和执行，可用工具取决于所选模型与协议。

在 Mac 上，无需密钥的本机 Anthropic Messages 服务（含兼容的 Magpie 网关）可直连。其他来源通过 CS Manager 的内存适配器和私有套接字接入项目。使用适配器时请保持管理器运行。完全退出后，重新打开管理器，按需补填 API Key 或网关密钥，并重启自定义后台。

### 图片与文档

选用支持图片输入的模型后，ChatGPT、OpenAI Chat Completions 和 OpenAI Responses 都能接收对话中的图片，包括工具生成的图表。选用远程模型时，对话、附图和相关文件内容都会交给所选服务处理。获取模型和连接测速不会发送这些内容，也不会测试模型能否看图。

- 图片须随消息内嵌，建议使用 PNG、JPEG、WebP 或静态 GIF。适配器不会根据消息中的路径、网址或文件 ID 取图。ChatGPT 使用本次请求独享的临时目录，按消息顺序编号传图，请求结束后清理目录。
- 上述三种接入方式支持内嵌文本。PDF 需要所选 API 和模型支持，使用 ChatGPT 时请改发页面截图或提取的文字。
- 这三种接入方式单张图片上限为 5 MiB 和 33,554,432 像素。每次请求最多 32 个编码附件，包含历史记录和编码后的附件在内，请求总大小不超过 32 MiB。ChatGPT 的对话文本另有 1 MiB 限制。服务商可能有更低的限制。

旧任务点击「Resume」后，如果历史中只剩图片说明，请重新附图或让工具重新生成图表。管理器不会从项目目录自动补取旧图。

### 文件夹授权和下载

在 Mac 的项目输入区点「+」→「Your files」→「Grant folder…」。点「Choose folder…」选择文件夹，或粘贴以 `/` 开头的完整路径。检查目录后，保留默认的「Read-only」或按需选择「Read & write」，再点「Grant this folder」。之后可在「Your files」查看、调整或撤销授权。授权仅覆盖所选目录及其内容，macOS 隐私权限仍然生效。

Windows 和 Linux 在浏览器中下载文件。Mac 自定义 APP 可保存项目文件、压缩包和图片预览中的本地文件。下载请求只发往当前工作区，不跟随重定向。同名文件会自动编号，已有文件不会被覆盖。

PDB 结构预览和多序列比对预览使用原版查看器及其完整性校验。升级后请在任务结束时重启自定义后台，重新打开项目以加载新版资源。预览文件本身不调用模型。

Mac 自定义 APP 的文件传输完成后，关闭项目窗口不会中断最后的保存步骤。此时若要完全退出管理器，请等保存完成后再退出。关闭窗口会取消仍在传输的下载。

### 数据与备份

自定义模式与原生模式分开保存项目。切换模型无需另建项目。Windows 每个 WSL2 发行版有自己的数据，请在原发行版下查找既有项目。

| 平台 | 自定义项目目录 |
| --- | --- |
| macOS | `~/Library/Application Support/CS Manager/escape-workspace/home/.claude-science/`，沿用 1.4.4 的目录 |
| Linux 或 Windows 所选 WSL2 发行版 | `~/.cs-manager/science/home/.claude-science/`，其中 `~` 指运行 Science 的 Linux 用户主目录 |

升级、备份或恢复前，请先等待任务完成并停止自定义后台。将 `operon-cli.db`、`encryption.key` 和其他关联文件一起备份。恢复时从同一份备份还原完整目录，避免混用不同版本的密钥和数据库。Mac「安装管理」中的「恢复上次安装」只恢复应用包。

## 连接测速

**绿点表示最近一次成功连接并读到了模型列表。** 毫秒数包含获取目录的时间。检测只读，不向任何模型发送消息。即使绿点亮起，也不能据此判断某个模型的推理权限、响应速度或剩余额度。仅手动填写模型 ID 不会验证该模型是否可用。

API Key 和网关密钥只在内存中保留，不随模型偏好保存。关闭窗口后管理器可能仍在托盘运行。完全退出后需要重新填写密钥。

### 自定义 API

在「模型库」填写新配置。已有配置时可点击「添加模型」。

| 字段 | 填写方式 |
| --- | --- |
| 配置名称 | 选填，留空时显示模型 ID |
| API 类型 | 按服务商文档选择 OpenAI Chat Completions、OpenAI Responses 或 Anthropic Messages |
| Base URL | 如 `https://api.example.com/v1` 或 `http://127.0.0.1:8000/v1`。允许路径前缀，缺少 `/v1` 时会自动补齐。不要附带请求路径、查询参数或密钥 |
| API Key | 无需认证时留空。OpenAI 两种接口默认用 Bearer，Anthropic 默认用 `x-api-key`。更改地址或 API 类型会清空输入框中的密钥 |
| 模型 ID | 点击「获取模型」后从列表选择，或填写服务商给出的 ID |

「获取模型」向 Base URL 下的 `/models` 发送一次 GET 请求，不跟随重定向。远程接口需用 HTTPS，本机回环地址可以使用 HTTP。需要重新测速时点击「刷新目录」。如果目录返回 401 或 403，请核对密钥、认证方式和目录访问权限。若服务商没有开放模型列表，可手动填写 ID 并保存。

### Magpie

先启动本机 Magpie 网关，在「Magpie」中点「自动检测」。管理器按 `MAGPIE_ADDR`、Magpie 运行状态文件、默认地址 `http://127.0.0.1:3425/v1` 的顺序确定地址，只连接本机回环服务。管理器会匿名核对网关公开状态并查询模型目录，不会启动网关或更改上游路由。

若模型目录要求认证，请填写网关密钥，再点「获取模型」。若公开状态也要求认证，可在「模型库」中使用自定义 API，填写网关地址和密钥。

### ChatGPT

选择「ChatGPT」，点「测试连接」即可重新测速并刷新模型目录。三端都由官方 Codex 使用当前用户的默认 ChatGPT 登录。管理器不会读取浏览器 Cookie、导入登录文件、启动新的登录流程或回退到环境变量里的 API Key。

| 主机 | 检测位置和检查方式 |
| --- | --- |
| macOS | 检查 ChatGPT 或 Codex 应用及内置 Codex 的签名 |
| Windows x64 | 检查主机上的官方独立安装、默认全局 npm 安装或包含 Codex 的 Microsoft Store 应用，验证可执行文件的 OpenAI 签名 |
| Linux x64 | 检查独立安装、`~/.local/bin`、系统目录、常见的全局 npm 和 nvm 安装，以及 `/opt` 或 `~/.local/share` 中带原生 Codex 的 ChatGPT 或 Codex 应用。核对原生程序架构、所有者和路径权限，跳过任意 PATH 包装脚本 |

Windows 主机负责订阅请求，模型目录、消息、附图和工具结果通过进程管道在主机和 WSL2 之间传递。管理器不会向 WSL2 复制 ChatGPT 凭据，也不需要额外开放模型服务端口。Linux 版通过当前用户的私有套接字连接 Science。

检测可能联网。套餐、可用模型和剩余额度以账号返回的信息为准。额度缺失时仍可读取目录，重置时间按本机时区显示。管理器不把登录令牌、账号或额度写入模型配置。

### 常见问题

| 现象 | 处理方法 |
| --- | --- |
| 已登录但没有模型 | 确认主机当前用户的官方 Codex 能看到 ChatGPT 登录。管理器使用默认用户目录，不继承自定义 `CODEX_HOME`。切换账号后重新点「测试连接」。 |
| 有绿点，首页仍显示「配置 ChatGPT」 | 检查当前目录是否仍包含已保存的模型和推理强度。重新选择后点「设为首选」。 |
| 找不到启动按钮或提示沙盒不可用 | 确认安装了官方 0.1.76 Linux x64 程序，在运行 Science 的 Linux 环境检查 bubblewrap、socat 和用户命名空间。使用普通用户启动，Linux 桌面需有默认浏览器。 |
| WSL2 断开或完全退出管理器 | 重新打开管理器，确认原发行版和首选模型，待模型目录刷新后点「启动自定义模式」尝试重连。若提示后台配置不同，请先停止空闲的自定义后台。 |
| 点击「重新打开」仍是旧模型 | 该按钮复用当前后台。确认任务结束后，停止自定义后台并按新配置启动。 |

## 原包校验与离线安装

以下步骤适用于 Apple Silicon Mac。管理器与 Claude Science 的安装包需要分别准备。管理器本身可直接运行桌面应用，也可[从本地 npm 安装包安装](../README.md#安装和更新-cs-manager)。

1. 保留官方 0.1.76 构建 `806773b6` 的原始 `Claude-Science-Desktop-darwin-arm64.zip`。原包大小为 207,663,498 字节。解压后重新压缩、改名的其他构建和符号链接都不能用作归档。
2. 将原包放到下方的归档目录并核对哈希。示例假设 ZIP 在当前用户的「下载」文件夹里。`cp -n` 会保留目标目录里已有的同名文件。
3. 若旧版正在运行，先保存工作、退出官方应用并停止后台。新环境可在首页点「一键安装」，已有安装时从齿轮 →「安装管理」检查版本。如果安装了 npm 启动器，也可执行 `cs-manager check-update`、`cs-manager install`。

```sh
archive_dir="$HOME/Library/Application Support/CS Manager/archives/0.1.76-806773b6"
zip_name="Claude-Science-Desktop-darwin-arm64.zip"
mkdir -p "$archive_dir"
cp -n "$HOME/Downloads/$zip_name" "$archive_dir/$zip_name"
shasum -a 256 "$archive_dir/$zip_name"
```

预期 SHA-256 为 `c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb`。若不匹配，请保留原文件并检查来源，不要继续安装。

管理器优先查询官方更新清单。清单无法获取时，可从经校验的本机归档安装。在线清单指向同一构建时，也可直接用匹配的本机 ZIP。清单无效、哈希不符或签名异常时会停止安装。管理器在临时目录内校验归档、应用签名、版本和固定指纹，不会用归档覆盖更高版本。离线归档仅用于安装应用。原生模式的登录和访问仍受官方服务与账号权限限制。

## 在本机复测

请在仓库根目录运行。常规测试使用模拟账号或模型目录。以下真实目录检查需主动设置环境变量，不发送对话。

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

在已启用沙盒的 Linux x64 系统上以普通用户运行。示例使用管理器默认安装路径，可改为官方 0.1.76 程序的绝对路径。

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

以上两项通过模拟订阅和本机网关验证模型来源切换和连接检测，不访问本机 ChatGPT 账号。另使用本机测试服务验证目录请求，覆盖匿名访问、错误密钥、两种鉴权方式、密钥遮罩以及更换地址时清空密钥。`compact` 使用 690 × 480 的深色窗口。设置 `CS_MANAGER_E2E_INSPECT_INSTALLED=1` 会读取本机安装及签名。

### Mac 原版 Projects 与启动入口

以下两项需要已安装且签名匹配的官方 0.1.76。默认从 `/Applications/Claude Science.app` 读取，也可以用 `CS_MANAGER_E2E_SOURCE` 指定应用路径。两项测试只允许向模拟模型服务发送获取目录的 GET 请求，不输入提示或发送对话。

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

### Mac 离线安装

可用已保留的官方 arm64 原包在临时目录验证离线安装。测试模拟清单不可用，检查应用签名和版本，不启动应用。

```sh
CS_TEST_SIGNED_ARCHIVE="$HOME/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip" \
  go test -count=1 -v -run '^TestOfficialArchiveOfflineInstall$' .
```

也可用同一份原包从首页验证「一键安装」。该用例将安装目标设为临时目录，模拟官方清单不可用，验证安装结果与再次检测。

```sh
CS_TEST_SIGNED_ARCHIVE="$HOME/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip" \
  CS_MANAGER_E2E=install go test -count=1 -v ./tests/managere2e
```
