# CS Manager

用 Go 和 MyGo 构建的桌面应用，集中管理 Claude Science 安装、独立本地模型对话和管理器更新。

| 发布目标 | Claude Science | 本地模型与管理器更新 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | 检测安装、安装官方原版、检查更新、启动已验签的原版、恢复上次安装 | 支持 |
| Windows · x64 | 探测已注册 WSL2 发行版中的 CS，可选择实例并在 Windows 浏览器中打开。安装与升级由该 Linux 发行版管理 | 支持 |
| Linux 桌面 · x64 | 探测常见可执行文件位置。尚无已接入的官方桌面发布源 | 支持 |

Linux 图形界面需要桌面会话及 GTK 3 运行库。无图形会话也能使用 `--version` 和 `check-update`。macOS 和 Windows/Linux 使用独立产物。

## 使用

- **Claude Science** 页面启动时读取安装状态。在未安装的 Mac 上点「安装官方原版」。更新前正常退出桌面与后台，确认后应用会重新核验发布版本、下载地址、架构和 Anthropic 签名，再原子交换应用包。应用备份在安装目录旁的 `.cs-manager-backups`。恢复会比对前后两份签名指纹，用户数据库继续使用当前内容。旧版 CS 能否打开新版数据库取决于上游的数据格式。
- **Windows WSL2** 页面显示 `claude-science --version` 返回的版本。扫描可能唤醒已停止的发行版。选择发行版后，管理器尝试复用该实例或启动本地服务，通过官方 CLI 获取回环登录链接并在默认浏览器中打开。当前启动器使用 8765 端口。CLI 也支持 `cs-manager launch "Ubuntu-24.04"`。发行版名称和版本用于识别安装，不代表对其中二进制文件的签名认证。
- **自定义模型** 可选择 Anthropic Messages 或 OpenAI Chat Completions 协议，填写兼容的本机服务地址，例如 `localhost:3425/v1`。可以获取目录选择模型，也可以手动填写 ID。目录连接和实际模型回复分别显示状态。支持 SSE 的服务会逐段显示回答，可随时停止，返回 JSON 的服务一次性显示完整回答。消息直接发送至回环服务。只保存连接设置，对话在本次会话内保留。此工作区运行在 CS Manager 中，原版 Claude Science 保留自身登录和项目环境。
- **管理器更新** 页面检查 npm 最新版本，并在用户确认后更新全局包。直接下载的桌面应用仍可独立运行。通过 npm 更新后，使用 `cs-manager` 启动新版本。

## 构建与验证

使用 `go.mod` 指定的 Go 版本。从任一目标系统运行 `go build .` 构建本机管理器。Apple Silicon Mac 可执行以下命令打包三个发布目标。

```sh
make test
make package
node --test npm/test/*.test.js
cd npm && npm pack
```

macOS 应用位于 `dist/CS Manager.app`。Windows、Linux 可执行文件和 macOS ZIP 位于 `npm/assets/`。要检查当前二进制或本机 CS，可运行 `cs-manager --version` 或 `cs-manager check-update`。

## 发布与更新

`main` 和拉取请求触发 CI。测试包括 Go 单元测试、界面交互、三个系统的构建以及 npm 打包启动检查。真实 CS 安装演练只对测试目录中的副本操作。设置 `CS_TEST_FRESH_INSTALL=1` 可启用空目录安装测试。`CS_TEST_OFFICIAL_UPGRADE_FROM` 可指定用于版本升级与恢复演练的旧官方原包。

维护者同步更新 `VERSION` 和 `npm/package.json` 后推送匹配的 `vX.Y.Z` 标签。发布工作流构建产物和 SHA-256 清单并上传到 GitHub Release。npm 发布使用受信发布者 OIDC，需由 `@cretu` npm 命名空间维护者为 `Cretu/CS-Manager` 的 `release.yml` 配置发布授权。首次发布完成后，用户可以用 `npm install -g @cretu/cs-manager` 安装，用 `cs-manager self-update` 更新。无需把 npm 凭据写入仓库。
