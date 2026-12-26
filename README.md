# CS Manager

用 Go 和 MyGo 构建的桌面应用，集中管理 Claude Science 启动模式、模型配置、安装和更新。

| 构建目标 | Claude Science | 模型目录与管理器更新 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | 选择已验签版本，启动原版 APP、自定义模型窗口或默认浏览器中的网页端，安装、升级和恢复 | 支持 |
| Windows · x64 | 启用 WSL2、部署 Ubuntu/官方 CS、选择发行版、打开浏览器工作区和停止后台 | 支持 |
| Linux · x64 | 检测安装和依赖、安装与更新官方 CLI、启动浏览器工作区、无桌面后台启动、停止并核验状态 | 支持 |

Linux 图形界面需要桌面会话及 GTK 3 运行库。无图形会话也能使用 `--version` 和 `check-update`。macOS 和 Windows/Linux 使用独立产物。

## 使用

- **Mac 原版模式** 「启动 APP」打开所选官方应用，登录和钥匙串授权由官方应用管理。「启动网页端」通过所选版本的本机服务在系统默认浏览器中打开工作区。也可使用 `cs-manager launch` 启动官方 APP，`cs-manager launch-local` 打开网页端，`cs-manager start` 和 `cs-manager stop` 控制后台。
- **Mac 自定义模型** 在管理器中点「获取模型」可查询服务目录，选择模型 ID 可保存启动配置。使用已验签的官方 0.1.76 和无需密钥的本机 HTTP 服务时，可在独立窗口或浏览器打开隔离工作区，按官方流程登录 Claude 账号。0.1.76 没有受支持的外部推理授权。即使已登录，隔离工作区也不能选择外部模型或执行推理，且不会把提示词转发给官方模型。
- **两端同时使用** 两种模式都可先开 APP 或网页端。后台启动后，随时点击「打开网页端」即可再次访问当前工作区。每次点击都会获取新的一次性链接，复用正在运行的后台。管理器显示 APP 和后台状态，不跟踪浏览器标签页。
- **Mac 启动进度** 首页底部显示当前步骤、具体操作和已用时间。首次使用自定义模型或更换配置时会构建并签名运行组件。后续启动会校验并复用匹配的组件。
- **共享项目文件夹** 在 Mac 自定义工作区的会话中，点「+」→「Your files」→「Grant folder…」。用「Choose folder…」选择本机或外接盘上的项目文件夹，也可粘贴完整路径。默认只读，点击「Grant this folder」后才会申请访问。可在「Your files」调整或撤销权限。
- **Mac 自定义模型目录** 地址可带 `/v1`。远程 HTTPS 或需 API Key 的服务可在 macOS 自定义模型启动页手动查询目录和选择 ID。可选择 `Bearer` 或 `x-api-key`，密钥仅保留在当前会话，更改地址后清空。每次获取只请求 `GET /v1/models?limit=100`。Linux、Windows 的模型管理仅查询回环服务。详见[启动模式说明](docs/local-workspace.md)。
- **菜单栏与系统托盘** 可从图标唤回窗口、检查状态、管理模型、复制首选模型 ID 或检查更新。Mac 检测到官方签名后，可在「原版模式」和「自定义模型」子菜单中启动 APP 或打开网页端。关闭管理器窗口会保留输入并隐藏到托盘。要完全退出，请选择「退出 CS Manager」。Linux 需要桌面支持 AppIndicator，无法创建图标时关闭窗口会退出管理器。
- **Mac 版本管理** 首页自动检测系统和用户目录中的应用。多版本时可在「本机 Claude Science 版本」切换，或点「选择应用…」指定其他位置。未安装时点「安装官方版」，有新版时点「升级安装」。断网时仍可启动已安装版本。更新前正常退出桌面与后台，确认后应用会重新核验发布版本、下载地址、架构和 Anthropic 签名，再原子交换应用包。应用备份在安装目录旁的 `.cs-manager-backups`。恢复会比对前后两份签名指纹，用户数据库继续使用当前内容。旧版 CS 能否打开新版数据库取决于上游的数据格式。
- **Linux 首次使用** 点「安装官方 CS」，管理器从官方发布桶读取 Linux x64 清单，校验 SHA-256 后原子安装到 `$XDG_DATA_HOME/cs-manager/bin`（默认 `~/.local/share/cs-manager/bin`）。Ubuntu/Debian 可通过图形授权或终端 sudo 安装 bubblewrap ≥ 0.8 和 socat；其他发行版使用自己的包管理器补齐依赖。请以普通用户运行。已有系统级安装可直接识别，后续由管理器安装的版本单独保存在用户目录。点击「打开浏览器工作区」走官方登录。结束任务后可点「停止 CS 后台」，更新前先确认服务已停止。
- **Linux 无桌面使用** 支持 `cs-manager check-update`、`cs-manager install`、`cs-manager start` 和 `cs-manager stop`。全局 npm 安装中，`cs-manager install` 安装或更新官方 Claude Science，`cs-manager self-update` 更新 CS Manager；`start` 仅启动或复用后台，`launch` 另外请求默认浏览器打开本地工作区。
- **Windows 首次使用** 在支持现代 `wsl --install` 的 Windows 10/11 x64 上，点「启用 WSL2 并部署 CS」。系统会请求管理员授权。若需要重启，请保存工作、重启并再次打开 CS Manager，管理器根据本机保存的部署进度继续。尚无 WSL2 发行版时安装 Ubuntu 24.04；首次启动可能需要在 Ubuntu 窗口创建普通 Linux 用户。已有 Debian/Ubuntu 可以直接选择部署。管理器为该发行版安装所需依赖，以普通用户运行 Anthropic 的 HTTPS 安装脚本，核验 CLI 版本后打开浏览器。登录和选择科研项目在浏览器完成。
- **停止与恢复** 关闭浏览器后后台仍可能运行。先保存工作，再点「停止 CS 后台」并确认，管理器会核对所选发行版中的 CS 状态。之后可点「在浏览器中打开 CS」再次启动。
- **Windows WSL2** 页面显示 `claude-science --version` 返回的版本。扫描可能唤醒已停止的发行版。选择发行版后，管理器尝试复用该实例或启动本地服务，通过官方 CLI 获取回环登录链接并在默认浏览器中打开。当前启动器使用 8765 端口。CLI 也支持 `cs-manager launch "Ubuntu-24.04"`。发行版名称和版本用于识别安装，不代表对其中二进制文件的签名认证。
- **模型管理** 选择 Anthropic Messages 或 OpenAI Chat Completions，填写本机服务地址，例如 `localhost:3425/v1`。点「获取模型」只请求 `GET /v1/models`，不会发送对话。可浏览、搜索或直接输入模型 ID，点「保存模型」加入列表。星标将首选模型置顶，便于从托盘复制 ID。编辑时可以移除本机配置。管理器会读取旧版单条配置，首次保存时转为列表。Mac 上符合条件的条目可点「用于自定义启动」回填到首页，核对目录后再选择启动方式。原版模式的模型和登录环境保持不变。
- **管理器更新** 页面检查 npm 最新版本，选择「通过 npm 更新」会更新全局包。直接下载的桌面应用仍可独立运行。更新后请完全退出管理器，再使用 `cs-manager` 启动新版本。

## 构建与验证

使用 `go.mod` 指定的 Go 版本。在 Apple Silicon Mac 上运行 `GOTOOLCHAIN=local make build` 可生成本机临时签名的应用。自定义工作区由 Go 构建、验证和管理，启动时无需系统 Python 或 Node.js。完整测试和 npm 分发需要 Node.js。隔离启动、官方登录页和重启测试见[本机复测](docs/local-workspace.md#在本机复测)。

```sh
make test
make package
node --test npm/test/*.test.js
cd npm && npm pack
```

macOS 应用位于 `dist/CS Manager.app`。Windows、Linux 可执行文件和 macOS ZIP 位于 `npm/assets/`。要检查当前二进制或本机 CS，可运行 `cs-manager --version` 或 `cs-manager check-update`。

## 发布与更新

推送到任一分支或提交拉取请求都会触发 CI。macOS 任务运行 `make test` 和 `make package`，测试 npm 启动器并打包三个平台的产物。Linux 和 Windows 分别运行 Go 测试、`go vet` 和版本检查，再离线安装同一份 npm 包并核对版本。Linux 还在临时用户目录演练官方 CLI 的安装、启动与停止，Windows 检查 WSL 部署状态。

需要 macOS 桌面或指定官方应用的测试可按[本机复测步骤](docs/local-workspace.md#在本机复测)单独运行。`CS_TEST_FRESH_INSTALL=1` 启用空目录安装测试，`CS_TEST_OFFICIAL_UPGRADE_FROM` 指定用于升级与恢复演练的旧官方原包。

两处版本号 `VERSION` 和 `npm/package.json` 都为 `1.5.0` 时，对应发布标签为 `v1.5.0`。推送标签后，发布工作流复用 CI；打包步骤会检查标签与两处版本号一致。CI 通过后，两个独立任务分别将三个平台的下载文件和 `SHA256SUMS` 附到 GitHub Release，并将同一次构建的 `cretu-cs-manager-1.5.0.tgz` 发布到 npm。

npm 发布使用 OIDC。包维护者需在 `@cretu/cs-manager` 的受信发布者设置中指定 GitHub 仓库 `Cretu/CS-Manager` 和工作流 `release.yml`。发布完成后，可用 `npm install -g @cretu/cs-manager` 安装，用 `cs-manager self-update` 更新。
