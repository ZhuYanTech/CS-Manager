# CS Manager

用 Go 和 MyGo 构建的桌面应用，集中管理 Claude Science 启动模式、模型目录、安装和更新。

| 发布目标 | Claude Science | 本地模型与管理器更新 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | 扫描和选择已安装版本，支持原版 APP、自定义模型窗口和 Ego Lite 网页端 | 支持 |
| Windows · x64 | 启用 WSL2、部署 Ubuntu/官方 CS、选择发行版、打开浏览器工作区和停止后台 | 支持 |
| Linux · x64 | 检测安装和依赖、安装与更新官方 CLI、启动浏览器工作区、无桌面后台启动、停止并核验状态 | 支持 |

Linux 图形界面需要桌面会话及 GTK 3 运行库。无图形会话也能使用 `--version` 和 `check-update`。macOS 和 Windows/Linux 使用独立产物。

## 使用

- **Mac 版本选择** 启动页扫描系统与用户的「应用程序」目录，按官方签名、版本和实际路径识别安装。多版本时可切换，也可用「选择应用…」指定其他位置的应用。未安装时点「安装官方版」。有较新的版本时，点「升级安装」并确认。断网时仍可启动已安装版本。
- **Mac 原版模式** 「启动 APP」打开所选官方应用，登录和钥匙串授权由官方应用管理。「启动网页端」使用该版本的本机服务，在 Ego Lite 打开页面。原版模式隐藏所有模型配置。`cs-manager launch` 启动官方 APP，`launch-local` 使用网页端，`start` 和 `stop` 控制后台。
- **Mac 运行状态** APP 和网页端分别显示运行状态，已打开的入口不能重复启动。关闭网页端对应的 Ego Lite 空间后可再次启动。官方 APP 需完全退出。后台运行时仍可打开另一入口。
- **Mac 自定义模型** 切换到「自定义模型」即可查看服务地址、API Key 和默认模型。本机支持 HTTP，远程使用 HTTPS，可带 `/v1`。需要认证时填写密钥原文，选择 `Bearer` 或 `x-api-key`，再点「获取模型」。每次只发送 `GET /v1/models?limit=100`，不发送对话或工具请求。密钥只在当前会话保留，修改服务地址会清空密钥。
- **启动范围** 自定义模型需要官方 0.1.76。「启动 APP」使用 Manager 的独立桌面窗口，「启动网页端」使用同一后台的 Ego Lite 页面。已保存的配置可直接复用。地址或默认模型变更后，在后台空闲时点「停止后台」，再启动生效。远程服务和需要密钥的服务当前仅支持获取和选择模型。原版 0.1.76 的 Projects 要求 Claude 账号登录。详细验证范围见[启动模式说明](docs/local-workspace.md)。
- **Mac 安装与更新** 首页自动读取本机安装状态并在后台查询版本，也可在首页的 Claude Science 一行点「检查版本」。更新前正常退出桌面与后台，确认后应用会重新核验发布版本、下载地址、架构和 Anthropic 签名，再原子交换应用包。应用备份在安装目录旁的 `.cs-manager-backups`。恢复会比对前后两份签名指纹，用户数据库继续使用当前内容。旧版 CS 能否打开新版数据库取决于上游的数据格式。
- **Linux 首次使用** 点「安装官方 CS」，管理器从官方发布桶读取 Linux x64 清单，校验 SHA-256 后原子安装到 `$XDG_DATA_HOME/cs-manager/bin`（默认 `~/.local/share/cs-manager/bin`）。Ubuntu/Debian 可通过图形授权或终端 sudo 安装 bubblewrap ≥ 0.8 和 socat；其他发行版使用自己的包管理器补齐依赖。请以普通用户运行。已有系统级安装可直接识别，后续由管理器安装的版本单独保存在用户目录。点击「打开浏览器工作区」走官方登录。结束任务后可点「停止 CS 后台」，更新前先确认服务已停止。
- **Linux 无桌面使用** 支持 `cs-manager check-update`、`cs-manager install`、`cs-manager update`、`cs-manager start` 和 `cs-manager stop`。`start` 仅启动或复用后台，`launch` 另外请求默认浏览器打开本地工作区。
- **Windows 首次使用** 在支持现代 `wsl --install` 的 Windows 10/11 x64 上，点「启用 WSL2 并部署 CS」。系统会请求管理员授权。若需要重启，请保存工作、重启并再次打开 CS Manager，管理器根据本机保存的部署进度继续。尚无 WSL2 发行版时安装 Ubuntu 24.04；首次启动可能需要在 Ubuntu 窗口创建普通 Linux 用户。已有 Debian/Ubuntu 可以直接选择部署。管理器为该发行版安装所需依赖，以普通用户运行 Anthropic 的 HTTPS 安装脚本，核验 CLI 版本后打开浏览器。登录和选择科研项目在浏览器完成。
- **停止与恢复** 关闭浏览器后后台仍可能运行。先保存工作，再点「停止 CS 后台」并确认，管理器会核对所选发行版中的 CS 状态。之后可点「在浏览器中打开 CS」再次启动。
- **Windows WSL2** 页面显示 `claude-science --version` 返回的版本。扫描可能唤醒已停止的发行版。选择发行版后，管理器尝试复用该实例或启动本地服务，通过官方 CLI 获取回环登录链接并在默认浏览器中打开。当前启动器使用 8765 端口。CLI 也支持 `cs-manager launch "Ubuntu-24.04"`。发行版名称和版本用于识别安装，不代表对其中二进制文件的签名认证。
- **本机连接诊断** Mac 从「自定义模型」进入，其他平台从「设置」进入。可选择 Anthropic Messages 或 OpenAI Chat Completions 协议，填写兼容的本机服务地址，例如 `localhost:3425/v1`。可以获取目录选择模型，也可以手动填写 ID。诊断页有独立的临时密钥输入框，Anthropic 使用 `x-api-key`，OpenAI 使用 `Bearer`。目录连接和实际模型回复分别显示状态。支持 SSE 的服务会逐段显示回答，可随时停止，返回 JSON 的服务一次性显示完整回答。消息直接发送至回环服务。只保存连接设置，对话在本次会话内保留。测试页面可验证接口和流式回复，Claude Science 的项目、会话和工具在 CS 中使用。
- **管理器更新** Mac 在首页的 CS Manager 一行，其他平台在「设置」页检查 npm 最新版本，并在用户确认后更新全局包。直接下载的桌面应用仍可独立运行。通过 npm 更新后，使用 `cs-manager` 启动新版本。

## 构建与验证

在 Apple Silicon Mac 上使用 Go 1.27.3 或更新的兼容版本。本机已用 Homebrew 的 Go 1.27.5 构建验证。

```sh
GOTOOLCHAIN=local make test
GOTOOLCHAIN=local make build
open 'dist/CS Manager.app'
```

`make test` 还需要 Python 3 和 Node.js。`make build` 生成供本机使用的临时签名应用。要检查构建版本，可运行 `'dist/CS Manager.app/Contents/MacOS/CS Manager' --version`。

跨平台打包可用 `make package`，产物在 `npm/assets/`。npm 启动器可用 `node --test npm/test/*.test.js` 验证。

## 发布与更新

`main` 和拉取请求触发 CI。测试包括 Go 单元测试、界面交互、三个系统的构建以及 npm 打包启动检查。真实 CS 安装演练只对测试目录中的副本操作。设置 `CS_TEST_FRESH_INSTALL=1` 可启用空目录安装测试。`CS_TEST_OFFICIAL_UPGRADE_FROM` 可指定用于版本升级与恢复演练的旧官方原包。

维护者同步更新 `VERSION` 和 `npm/package.json` 后推送匹配的 `vX.Y.Z` 标签。发布工作流构建产物和 SHA-256 清单并上传到 GitHub Release。npm 发布使用受信发布者 OIDC，需由 `@cretu` npm 命名空间维护者为 `Cretu/CS-Manager` 的 `release.yml` 配置发布授权。首次发布完成后，用户可以用 `npm install -g @cretu/cs-manager` 安装，用 `cs-manager self-update` 更新。无需把 npm 凭据写入仓库。
