# CS Manager

检测、安装和启动 Claude Science 独立版。可以使用官方账号进入原生模式，也可以在自定义模式下用已有的 ChatGPT 订阅打开 Projects。

[安装和更新](#安装和更新-cs-manager) · [接入 ChatGPT](#使用-chatgpt-订阅) · [模型配置与排错](docs/local-workspace.md) · [下载独立版](https://github.com/ZhuYanTech/CS-Manager/releases/latest)

## 平台与模式

**原生模式**沿用 Claude Science 官方登录和授权。[Claude Science 已迁入 Claude](https://claude.com/docs/claude-science/overview)，保留独立版安装包不会延长账号访问期限。Mac 用户可从齿轮 →「安装管理」→「打开 Claude」进入新版。

**自定义模式**需要校验通过的官方 Claude Science 0.1.76。使用所选模型服务，无需登录 Claude。项目和历史记录与原生模式分开保存，模型用量和权限由所选服务决定。

| 运行管理器的主机 | 自定义模式可用来源 | 项目打开方式 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | ChatGPT、自定义 API、Magpie | Mac 应用或浏览器 |
| Windows 10/11 · x64 | Windows 主机的 ChatGPT | Windows 浏览器，后台运行在所选 WSL2 发行版 |
| Linux · x64 | 当前 Linux 用户的 ChatGPT | Linux 桌面的默认浏览器 |

三端「模型配置」都能查询 ChatGPT、自定义 API 和 Magpie 的模型目录。**Windows 和 Linux 目前只有 ChatGPT 能用于自定义项目。**

## 安装和更新 CS Manager

安装与主机架构匹配的 Node.js 20 或更高版本。在 Windows 上请打开 **Windows PowerShell** 执行命令。npm 包包含管理器和启动器，首次运行时可从首页单独安装 Claude Science。

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

### 已通过 npm 安装

在「管理器更新」中点击「通过 npm 更新」。Mac 的入口在右上角齿轮中，Windows 和 Linux 的入口在侧栏。更新后从菜单栏或托盘完全退出，再运行 `cs-manager`。

也可以等任务结束、停止自定义后台并退出管理器后，在终端更新。

```sh
cs-manager self-update
cs-manager --version
cs-manager
```

`cs-manager self-update` 更新全局 npm 包。`cs-manager install` 安装或更新的是 Claude Science。独立下载的管理器不会被 npm 覆盖。

<details>
<summary>从旧包 @cretu/cs-manager 迁移，或使用离线安装包</summary>

通过旧版本地安装包全局安装的用户需手动切换一次包名。先保留旧安装包，在空目录运行 `npm pack @zhuyan-tech/cs-manager@latest --ignore-scripts`，或从 [GitHub Releases](https://github.com/ZhuYanTech/CS-Manager/releases) 下载新版 `.tgz` 并核对 `SHA256SUMS`。

确认文件就绪后完全退出管理器。在安装包所在目录执行以下命令，按实际版本替换文件名。首次离线安装可跳过卸载步骤。

```sh
npm uninstall --global --ignore-scripts @cretu/cs-manager
npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.5.6.tgz
cs-manager --version
```

</details>

## 使用 ChatGPT 订阅

1. **确认主机登录**。如果主机上的官方 Codex 已能识别 ChatGPT 账号，直接使用即可。仅在浏览器登录 ChatGPT 或只配置 API Key 无法提供订阅登录。管理器使用当前用户的默认 Codex 目录。
2. **选择模型**。从齿轮或侧栏进入「模型配置」→「ChatGPT」，点击「测试连接」。选好模型和推理强度后，点「设为首选」。
3. **打开项目**。确认已[安装 Claude Science](#安装与启动-claude-science)。Mac 在首页选择「自定义模式」后启动应用或网页端。Windows 和 Linux 点「启动自定义模式」。Windows 需要先选好 WSL2 发行版。
4. **切换配置**。保持管理器运行。「重新打开」沿用当前后台。要更换首选模型或发行版，请等任务结束后停止自定义后台，再按新配置启动。

**Windows 无需在 WSL2 中安装或登录 Codex。** 订阅请求由 Windows 主机上的 Codex 处理。管理器通过进程管道与 WSL2 通信，不复制 ChatGPT 凭据，也不在主机额外开放模型端口。Linux 直接使用运行管理器的桌面用户的 Codex。

**绿点表示最近一次成功读取模型目录。** 测速包含获取目录的时间，不发测试对话。额度信息由账号返回，单个模型的推理权限、图片能力和生成速度需要实际使用才能确认。

### 连接测速与模型列表

- **自定义 API** 在「模型库」选择 API 类型，填写 Base URL 和所需的 API Key，点「获取模型」。支持 Anthropic Messages、OpenAI Chat Completions 和 OpenAI Responses。远程接口使用 HTTPS，本机回环地址可使用 HTTP。
- **Magpie** 启动本机网关，点「自动检测」。默认地址为 `http://127.0.0.1:3425/v1`。按需填写网关密钥后获取模型。
- **图片和工具** 选用支持图片的模型后，发送给模型的内容可能包含附件和工具生成的图表。工具审批和执行由 Claude Science 负责。详见[图片与文档](docs/local-workspace.md#图片与文档)。

API Key 和网关密钥仅保留在管理器内存中。退出后需重新填写。升级或备份项目前请先停止后台，连同数据库和原始加密密钥一起保存。参见[数据与备份](docs/local-workspace.md#数据与备份)和[常见问题](docs/local-workspace.md#常见问题)。

## 安装与启动 Claude Science

### macOS

未检测到独立版时，在首页点「一键安装」。也可从齿轮 →「安装管理」切换版本，或点「选择应用…」指定位置。管理器检查下载信息和签名，在安装目录旁的 `.cs-manager-backups` 保留应用备份。恢复应用不回滚项目数据库。离线安装需要官方 arm64 原始 ZIP，见[原包校验与离线安装](docs/local-workspace.md#原包校验与离线安装)。

### Linux 与 Windows

- **Windows** 在支持 `wsl --install` 的主机上点「启用 WSL2 并部署 CS」。若需重启，重新打开管理器即可继续。可选已有的 Ubuntu 或 Debian，或安装 Ubuntu 24.04。首次启动发行版时，请创建普通用户。扫描版本可能唤醒已停止的发行版。
- **Linux** 在桌面会话中以普通用户点「安装官方 CS」。管理器检查官方清单和 SHA-256，默认安装到 `~/.local/share/cs-manager/bin`，也支持 `XDG_DATA_HOME`。Ubuntu 和 Debian 可按提示安装 bubblewrap ≥ 0.8 和 socat。其他发行版请用系统包管理器安装。桌面界面需要 GTK 3，打开项目需要默认浏览器。
- **官方登录** Windows 点「在浏览器中打开 CS」，Linux 点「打开浏览器工作区」。关闭浏览器后后台可能继续运行，结束任务后可点「停止 CS 后台」。这与自定义模式的「停止自定义后台」分别控制两个服务。

### 常用命令

| 命令 | 用途 |
| --- | --- |
| `cs-manager check-update` | 检查 Claude Science 安装和版本 |
| `cs-manager install` | 在 Mac 或 Linux 上安装或更新官方独立版 |
| `cs-manager launch` | 启动原生模式，Windows 可用 `cs-manager launch "Ubuntu-24.04"` 选择发行版 |
| `cs-manager launch-local` | 打开原生网页端 |
| `cs-manager start` / `cs-manager stop` | 在 Mac 或 Linux 上启动或停止官方后台，适用于无桌面的 Linux |

## 构建与验证

在 Apple Silicon Mac 上使用 `go.mod` 指定的 Go 版本和 Node.js。只构建 Mac 应用可运行 `make build`。单独构建 Windows 版请用 `make windows`，它会先编译并嵌入 WSL2 组件。另见 [PowerShell 构建步骤](resources/wsl/README.md)。

```sh
make test
make package
node --test npm/test/*.test.js
cd npm && npm pack
```

Mac 应用位于 `dist/CS Manager.app`，各平台分发文件位于 `npm/assets/`。打包前会检查版本号、目标架构和 Windows 包内的 WSL2 组件。[本机复测](docs/local-workspace.md#在本机复测)涵盖只读目录检测、Linux 与 WSL2 转发测试、Mac 安装及项目回归。

## 发布与更新

分支推送和拉取请求触发 [CI](.github/workflows/ci.yml)。发布时将 `VERSION` 和 `npm/package.json` 更新为同一版本，并在 `docs/releases/` 中按版本号添加说明。推送匹配的 `v<版本号>` 标签后，[Release](.github/workflows/release.yml) 会重新运行 CI。

- macOS 构建三平台产物并打包。Windows 与 Linux 运行原生测试，离线安装同一份 npm 包并核对版本。Linux 还会在官方 0.1.76 上验证模拟模型目录和转发程序。
- CI 通过后，工作流用 npm 受信发布者和 OIDC 发布 `@zhuyan-tech/cs-manager`。并行的 GitHub Release 任务附上同一份 npm 包、三平台程序及 `SHA256SUMS`。
- 若 GitHub Release 已就绪而 npm 尚无对应版本，可从 `main` 手动运行 Release 工作流，提供标签及从受信构建独立取得的 npm 包 SHA-256。工作流核对文件、包名、版本和仓库后补发原包，保留原标签。
