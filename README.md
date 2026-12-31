# CS Manager

在 macOS、Windows 和 Linux 上安装、检查和启动 Claude Science 最后一个独立版 **0.1.76**。原生模式沿用官方登录，自定义模式可以用已有的 ChatGPT 订阅打开 Projects。

[下载最新版](https://github.com/ZhuYanTech/CS-Manager/releases/latest) · [首次启动](#安装与启动-claude-science) · [接入 ChatGPT](#使用-chatgpt-订阅) · [升级与迁移](docs/releases/README.md) · [常见问题](docs/local-workspace.md#常见问题)

## 安装和更新 CS Manager

### 下载独立程序

选择运行管理器的电脑系统。独立程序可以直接运行，无需先安装 Node.js。可在[同一次发布](https://github.com/ZhuYanTech/CS-Manager/releases/latest)中下载 `SHA256SUMS` 核对文件。

| 系统 | 下载 | 启动 |
| --- | --- | --- |
| Windows 10/11 x64 | [Windows EXE](https://github.com/ZhuYanTech/CS-Manager/releases/latest/download/cs-manager-win32-x64.exe) | 在 Windows 上双击 EXE，按「环境准备」页提示操作 |
| macOS 13+ · Apple Silicon | [Mac ZIP](https://github.com/ZhuYanTech/CS-Manager/releases/latest/download/CS-Manager-darwin-arm64.zip) | 解压后打开 `CS Manager.app` |
| Linux x64 | [Linux 可执行文件](https://github.com/ZhuYanTech/CS-Manager/releases/latest/download/cs-manager-linux-x64) | 在下载目录运行 `chmod +x cs-manager-linux-x64`，然后运行 `./cs-manager-linux-x64` |

### 通过 npm 安装

如果希望用 `cs-manager` 命令启动和更新，请先安装与主机架构匹配的 Node.js 20 或更高版本。Windows 用户在主机的 PowerShell 中运行。无需登录 npm。

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

两种安装方式都先安装管理器。确认安装 Claude Science 后，管理器才会获取对应平台的原包。需要离线安装时，请提前准备[原包和系统依赖](docs/local-workspace.md#原包校验与离线安装)。

## 安装与启动 Claude Science

<a id="linux-与-windows"></a>

### Windows 环境准备

首次打开会检测以下三项。环境已就绪时直接进入主界面。缺少组件时，在「环境准备」页点 **开始准备**，无需手动打开 Ubuntu。

| 阶段 | 管理器会做什么 | 你可能需要做什么 |
| --- | --- | --- |
| 1. WSL2 | 检查并按需启用 WSL2 和虚拟机平台 | 确认 Windows 管理员授权。提示「等待重启」时，保存工作并重启电脑，再用同一 Windows 账户打开管理器 |
| 2. Ubuntu 和依赖 | 复用现有 WSL2 发行版，或安装、注册并初始化 Ubuntu 24.04，补齐依赖 | 已有项目时选原来的 Ubuntu 或 Debian。新装 Ubuntu 无需手填用户名和密码 |
| 3. Claude Science | 在 Windows 校验 Linux x64 原包，传入所选发行版，再次校验、安装并复核版本 | 等待完成，验证通过后自动进入主界面 |

如果旧版反复提示「Ubuntu 尚未就绪」，先退出旧管理器，打开[新版 EXE](https://github.com/ZhuYanTech/CS-Manager/releases/latest/download/cs-manager-win32-x64.exe)。即使 WSL 提示没有已安装的分发版，也可以直接从准备页继续。详见[准备中断、用户初始化与发行版选择](docs/local-workspace.md#windows-环境准备)。

### macOS

打开管理器，未安装时点「一键安装」。旧版用户先保存工作、退出旧应用并停止后台，再点「一键更新」。管理器会验证签名和指纹，升级旧版官方应用时在安装目录旁的 `.cs-manager-backups` 保留应用备份。项目需[单独备份](docs/local-workspace.md#数据与备份)。

### Linux

在桌面会话中以普通用户打开管理器，点「一键安装」或「一键更新」。图形界面需要 GTK 3，打开项目需要默认浏览器。Ubuntu 和 Debian 可按提示安装 bubblewrap ≥ 0.8 和 socat，其他发行版请用系统包管理器安装。默认安装目录为 `~/.local/share/cs-manager/bin`，也支持 `XDG_DATA_HOME`。

## 平台与模式

| 模式 | 登录和模型来源 | 在哪里打开 |
| --- | --- | --- |
| 原生模式 | 使用 Claude Science 的官方登录和授权 | Mac 应用或浏览器，Windows 和 Linux 使用浏览器 |
| 自定义模式 | 三端均可用主机上的 ChatGPT 订阅。Mac 还可用自定义 API 和 Magpie | Mac 应用或浏览器，Windows 和 Linux 使用浏览器。Windows 后台在所选 WSL2 发行版内运行 |

[Claude Science 已迁入 Claude](https://claude.com/docs/claude-science/overview)。保留独立版不会延长官方账号的访问期限。自定义项目与原生项目分开保存，无需登录 Claude，模型用量和权限由所选服务决定。

顶部可切换「原生模式」「自定义模式」和「系统配置」。启动页右上角可切换跟随系统、浅色、深色，管理器会记住选择。

## 使用 ChatGPT 订阅

1. 在**运行管理器的电脑上**确认官方 Codex 已使用 ChatGPT 账号登录。仅登录网页版或配置 API Key 无法提供订阅登录。Windows 用户无需在 WSL2 内安装或登录 Codex。
2. 点「系统配置」→「模型配置」→「ChatGPT」→「测试连接」。选好模型与推理强度，点「设为首选」。绿点表示上次读取模型目录成功，测速不发送对话。
3. 切到「自定义模式」并选择模型。Mac 点「启动 APP」或「启动网页端」。Windows 和 Linux 点「启动自定义模式」。
4. 使用时保持管理器运行。「重新打开」会沿用当前后台。要切换模型服务或发行版，请等任务完成，停止自定义后台后再启动。

### 连接测速与模型列表

三端均可查询[自定义 API](docs/local-workspace.md#自定义-api)、[Magpie](docs/local-workspace.md#magpie) 和 [ChatGPT](docs/local-workspace.md#chatgpt) 的模型目录。Windows 和 Linux 的自定义项目目前只支持 ChatGPT。API Key 和网关密钥只保留在内存中，退出后需重新填写。发送附件前请查看[图片与文档支持范围](docs/local-workspace.md#图片与文档)。

## 更新 CS Manager

窗口标题显示正在运行的管理器版本。请先保存工作、等任务完成并停止自定义后台。关闭窗口后程序可能仍在托盘或菜单栏运行。

- **独立程序**可从[发布页](https://github.com/ZhuYanTech/CS-Manager/releases/latest)下载新版，完全退出旧版后打开新文件。npm 更新不会覆盖独立程序。
- **全局 npm 安装**可在「系统配置」→「系统更新」点「检查更新」，再点「更新并重启」。若已安装新版，点「立即重启」。自动检查默认开启，可在同一处关闭。
- **命令行更新**请先退出管理器，运行 `cs-manager self-update`，再用 `cs-manager --version` 核对版本。`cs-manager install` 用于安装 Claude Science。

从旧包 `@cretu/cs-manager` 迁移、从 1.6.1 升级或需要离线安装时，请看[分版本升级说明](docs/releases/README.md)。

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `cs-manager check-update` | 检查 Claude Science 安装和版本 |
| `cs-manager install` | 安装或更新至官方独立版 0.1.76，Windows 使用 WSL2 |
| `cs-manager launch` | 启动原生模式，Windows 可用 `cs-manager launch "Ubuntu-24.04"` 选择发行版 |
| `cs-manager launch-local` | 打开原生网页端 |
| `cs-manager start` / `cs-manager stop` | 在 Mac 或 Linux 上启动或停止官方后台，适用于无桌面的 Linux |

## 构建与验证

[开发指南](docs/development.md)列出了代码目录、三平台构建命令、单元测试和本机复测步骤。运行 `make test` 检查代码，使用 `make windows` 构建带 WSL2 转发程序的 EXE。

## 发布与更新

查看[历次版本与升级操作](docs/releases/README.md)。维护者可查阅[发布流程与失败恢复](docs/releasing.md)。
