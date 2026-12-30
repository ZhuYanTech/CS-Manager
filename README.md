# CS Manager

CS Manager 用于检测、安装和启动 Claude Science 独立版。Mac 版可在 Claude Science 的 Projects 中使用自定义 API、Magpie 或 ChatGPT。

[Claude Science 已迁入 Claude](https://claude.com/docs/claude-science/overview)。Mac 上可点右上角齿轮 →「安装管理」→「打开 Claude」。原生模式仍需官方登录和授权，保留安装包无法延长账号访问期限。

| 平台 | 可检测的模型来源 | Claude Science 独立版 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | 自定义 API、Magpie、ChatGPT | 原生模式、自定义模式、网页端、版本管理 |
| Windows · x64 | 自定义 API、Magpie | WSL2 部署、发行版选择、网页端和后台管理 |
| Linux · x64 | 自定义 API、Magpie | CLI 安装更新、网页端、无桌面后台管理 |

Linux 图形界面需要桌面会话及 GTK 3 运行库。无图形会话也能使用 `--version` 和 `check-update`。

## Mac 首页与设置

首页顶栏只有「原生模式」「自定义模式」和设置齿轮。

- **原生模式** 打开官方 Claude Science 应用或网页端，保留官方登录流程。
- **自定义模式** 需要通过签名校验的官方 Claude Science 0.1.76。点齿轮 →「模型配置」，选择来源并设为首选，返回首页启动 APP 或网页端。此模式使用所选模型服务，无需登录 Claude，也不使用 Claude 账号的云端权益。模型服务本身可能需要密钥或已有账号。

1.5.3 恢复了 1.4.4 自定义模式的 Projects 界面和历史库，保留原有的模型选择、文件夹授权、工具审批，以及 1.5 的文件下载。APP 和网页端共用同一个自定义后台。升级前请保存工作并停止空闲后台，升级后可直接打开原项目。原生模式的数据单独保留。

点击右上角齿轮进入设置。

| 入口 | 用途 |
| --- | --- |
| 返回首页 | 回到模式选择和启动界面 |
| 模型配置 | 检测来源、查看耗时、获取模型列表、保存模型偏好 |
| 本机服务 | 选择兼容 Anthropic Messages 的本机模型服务 |
| 安装管理 | 检测或选择本机版本、安装、升级、恢复，也可打开 Claude 桌面端 |
| 管理器更新 | 检查 npm 上的 CS Manager 版本 |

### 连接测速与模型列表

从齿轮进入「模型配置」后选择来源。**绿点只表示最近一次成功读取了模型目录**。耗时包含读取目录的时间，无法据此判断生成速度、单个模型的推理权限或可用额度。检测只读，不发消息。

- **自定义 API** 选择 API 类型，填写 Base URL 和需要的 API Key，点击「获取模型」。支持 OpenAI Chat Completions、OpenAI Responses 和 Anthropic Messages。远程接口要求 HTTPS，本机回环地址可用 HTTP。
- **Magpie** 启动本机网关后点「自动检测」。默认地址为 `http://127.0.0.1:3425/v1`。按需填写网关密钥后获取模型。
- **ChatGPT** Mac 版校验本机官方应用及其内置 Codex，读取已有的 ChatGPT 登录、模型列表和可用的套餐、额度信息。套餐以账号返回的信息为准。ChatGPT 通过本机 Codex 接收文字和图片，工具由 Claude Science 审批及执行。

选用支持图片输入的模型后，发送给模型的内容可包含上传的图片和工具生成的图表。使用远程模型时，这些图片也会发给所选服务。绿色圆点只表示模型目录可访问。详见[图片与文档](docs/local-workspace.md#图片与文档)。

支持 Anthropic Messages 且无需密钥的本机服务（含兼容的 Magpie 网关）沿用 1.4.4 的直连方式。其他来源通过 CS Manager 内存中的适配器接入原项目，使用本机私有套接字通信。使用这类来源时请保持管理器运行。完全退出管理器后，需重新填写所需的密钥并重启自定义后台。工具能否使用取决于协议和模型。

自定义模式的项目、历史记录和加密密钥保存在 `~/Library/Application Support/CS Manager/escape-workspace/home/.claude-science/`。请先停止后台，再备份整个目录。详见[模型配置与原版项目](docs/local-workspace.md)。

API Key 和网关密钥只保留在内存中。关闭窗口后管理器可能继续在菜单栏或托盘运行。选择「退出 CS Manager」可结束本次运行。Linux 需要桌面支持 AppIndicator，无法创建图标时关闭窗口会退出管理器。

## 安装与启动 Claude Science

### macOS

未检测到独立版时，在首页点「一键安装」。也可以从齿轮 →「安装管理」查看系统和用户目录中的安装，切换「本机版本」或点「选择应用…」指定其他位置。更新前请保存工作，退出桌面端并停止后台。管理器会核对发布版本、下载地址、架构和 Anthropic 签名，再原子替换应用包。安装目录旁的 `.cs-manager-backups` 保留应用备份。恢复时会比对两份签名指纹，用户数据库继续使用当前内容。旧版能否打开新版数据库取决于上游的数据格式。

安装 npm 启动器后，可用 `cs-manager check-update` 检查版本，`cs-manager install` 安装或更新官方版。用 `cs-manager launch` 打开原版应用，`cs-manager launch-local` 打开网页端，`cs-manager start` 和 `cs-manager stop` 控制官方后台。

**离线安装** 需要提前保留官方 arm64 原始 ZIP。将 0.1.76 构建 `806773b6` 的原包放到以下位置，再从「安装管理」安装或运行 `cs-manager install`。更新清单无法获取时，管理器会核对归档的大小和 SHA-256，安装前再检查签名和固定指纹。已安装的更高版本不会被降级。详见[原包校验与离线安装](docs/local-workspace.md#原包校验与离线安装)。

```text
~/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip
```

### Linux 与 Windows

- **Linux 首次使用** 点「安装官方 CS」，管理器从官方发布桶读取 Linux x64 清单，校验 SHA-256 后原子安装到 `$XDG_DATA_HOME/cs-manager/bin`（默认 `~/.local/share/cs-manager/bin`）。Ubuntu/Debian 可通过图形授权或终端 sudo 安装 bubblewrap ≥ 0.8 和 socat。其他发行版使用自己的包管理器补齐依赖。请以普通用户运行。已有系统级安装可直接识别，后续由管理器安装的版本单独保存在用户目录。点击「打开浏览器工作区」走官方登录。结束任务后可点「停止 CS 后台」，更新前先确认服务已停止。
- **Linux 无桌面使用** 支持 `cs-manager check-update`、`cs-manager install`、`cs-manager start` 和 `cs-manager stop`。`cs-manager install` 安装或更新官方 Claude Science。`start` 仅启动或复用后台，`launch` 另外请求默认浏览器打开本地工作区。
- **Windows 首次使用** 在支持现代 `wsl --install` 的 Windows 10/11 x64 上，点「启用 WSL2 并部署 CS」。系统会请求管理员授权。若需要重启，请保存工作、重启并再次打开 CS Manager，管理器根据本机保存的部署进度继续。尚无 WSL2 发行版时安装 Ubuntu 24.04。首次启动可能需要在 Ubuntu 窗口创建普通 Linux 用户。已有 Debian/Ubuntu 可以直接选择部署。管理器为该发行版安装所需依赖，以普通用户运行 Anthropic 的 HTTPS 安装脚本，核验 CLI 版本后打开浏览器。登录和选择科研项目在浏览器完成。
- **停止与恢复** 关闭浏览器后后台仍可能运行。先保存工作，再点「停止 CS 后台」并确认，管理器会核对所选发行版中的 CS 状态。之后可点「在浏览器中打开 CS」再次启动。
- **Windows WSL2** 页面显示 `claude-science --version` 返回的版本。扫描可能唤醒已停止的发行版。选择发行版后，管理器尝试复用该实例或启动本地服务，通过官方 CLI 获取回环登录链接并在默认浏览器中打开。当前启动器使用 8765 端口。CLI 也支持 `cs-manager launch "Ubuntu-24.04"`。发行版名称和版本用于识别安装，不代表对其中二进制文件的签名认证。

## 安装和更新 CS Manager

可从 [GitHub Releases](https://github.com/ZhuYanTech/CS-Manager/releases) 下载独立桌面应用。若希望通过 npm 更新管理器，请安装与目标平台架构相符的 Node.js 20 或更高版本。新用户可在 npm 包上线后运行以下命令。

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

### 从旧版离线包迁移

仅通过旧版 `.tgz` 全局安装了 `@cretu/cs-manager` 的用户需要手动迁移一次。GitHub 上的 v1.5.3 未以旧包名在 npm 正式发布，旧启动器的 `self-update` 也不会切换包名。

先保留旧安装包，在空目录中运行 `npm pack @zhuyan-tech/cs-manager@1.5.4 --ignore-scripts`，或将可信的新版安装包复制到本机。**确认新安装包已就绪后**，从菜单栏或托盘完全退出 CS Manager。两个包共用 `cs-manager` 命令，请在安装包所在目录依次运行以下命令。如果尚未取得新包，请继续使用旧版。

```sh
npm uninstall --global --ignore-scripts @cretu/cs-manager
npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.5.4.tgz
cs-manager --version
```

首次离线安装时跳过卸载步骤，并按实际版本替换文件名。

### 后续更新

Mac 点齿轮 →「管理器更新」，Windows 和 Linux 从侧栏进入「管理器更新」。在这里可查询 npm 版本，点击「通过 npm 更新」安装已核对的新版全局包。全局安装也可运行 `cs-manager self-update`。更新后请从菜单栏或托盘完全退出管理器，再运行 `cs-manager`。单独下载的桌面应用不会被 npm 替换。详见 [npm 启动器说明](npm/README.md)。

## 构建与验证

使用 `go.mod` 指定的 Go 版本。在 Apple Silicon Mac 上运行 `GOTOOLCHAIN=local make build` 可生成本机临时签名的应用。启动时无需系统 Python 或 Node.js。完整测试和 npm 分发需要 Node.js。自定义模式和安装测试见[本机复测](docs/local-workspace.md#在本机复测)。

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

例如，`VERSION` 和 `npm/package.json` 都为 `1.5.5` 时，对应发布标签为 `v1.5.5`。推送标签后，发布工作流复用 CI。打包步骤会检查标签与两处版本号一致。CI 通过后，GitHub Release 会附上三个平台的程序、npm 安装包及 `SHA256SUMS`。另一个任务会将同一份 `zhuyan-tech-cs-manager-1.5.5.tgz` 发布到 npm。

npm 发布使用 OIDC。包维护者需为 `@zhuyan-tech/cs-manager` 配置 GitHub Actions 受信发布者，指定仓库 `ZhuYanTech/CS-Manager` 和工作流文件 `release.yml`。授权后，后续符合版本规则的标签即可触发自动发布。

若 GitHub Release 已包含经过验证的安装包，且 npm 尚未发布该版本，可从 `main` 手动运行 Release 工作流。填写发布标签和从受信构建独立取得的 npm 安装包 SHA-256。工作流核对文件、包名、版本及仓库后通过 OIDC 补发，不会重新构建或修改标签。
