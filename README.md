# CS Manager

检测、安装和启动 Claude Science 最后一个独立版 **0.1.76**。可以使用官方账号进入原生模式，也可以在自定义模式下用已有的 ChatGPT 订阅打开 Projects。

[安装和更新](#安装和更新-cs-manager) · [接入 ChatGPT](#使用-chatgpt-订阅) · [模型配置与排错](docs/local-workspace.md) · [下载独立版](https://github.com/ZhuYanTech/CS-Manager/releases/latest)

## 平台与模式

**原生模式**沿用 Claude Science 官方登录和授权。[Claude Science 已迁入 Claude](https://claude.com/docs/claude-science/overview)，保留独立版安装包不会延长账号访问期限。在 macOS 上，「启动 APP」和「启动网页端」分别打开独立版客户端和浏览器。

**自定义模式**需要校验通过的官方 Claude Science 0.1.76。使用所选模型服务，无需登录 Claude。项目和历史记录与原生模式分开保存，模型用量和权限由所选服务决定。

| 运行管理器的主机 | 自定义模式可用来源 | 项目打开方式 |
| --- | --- | --- |
| macOS 13+ · Apple Silicon | ChatGPT、自定义 API、Magpie | Mac 应用或浏览器 |
| Windows 10/11 · x64 | Windows 主机的 ChatGPT | Windows 浏览器，后台运行在所选 WSL2 发行版 |
| Linux · x64 | 当前 Linux 用户的 ChatGPT | Linux 桌面的默认浏览器 |

三端「模型配置」都能查询 ChatGPT、自定义 API 和 Magpie 的模型目录。**Windows 和 Linux 目前只有 ChatGPT 能用于自定义项目。**

## 安装和更新 CS Manager

安装与主机架构匹配的 Node.js 20 或更高版本。在 Windows 上请打开 **Windows PowerShell** 执行命令。管理器的 npm 包约 42 MB，包含三平台程序和启动器。安装或更新管理器不会下载 Claude Science，无需登录 npm。

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

首次启动会检测本机的 Claude Science。未安装时点「一键安装」，检测到可升级的旧版时点「一键更新」。确认后才获取当前平台的安装文件并显示进度，安装成功后自动进入首页。详见[安装与启动 Claude Science](#安装与启动-claude-science)。

窗口顶部可以直接切换「原生模式」「自定义模式」和「系统配置」。在原生模式或自定义模式下，右上角的三个图标依次是「跟随系统」「浅色」「深色」。首次启动默认跟随系统，之后会记住上次选择。

### 更新 CS Manager

窗口标题显示正在运行的管理器版本。点顶部「系统配置」，在「模型配置」下方找到「系统更新」。**自动检查更新默认开启**，每次启动时查询 npm 的 `latest`，首页短暂显示检查状态。关闭后不再自动检查或显示启动提示，仍可点「检查更新」。

发现新版时会弹窗。等任务结束、保存工作并停止自定义后台后，点「更新并重启」。管理器会更新全局 npm 包，核对包版本和新启动器实际运行的版本，再自动重启。如果新版已安装，直接点「立即重启」。

macOS 和 Windows 的新版启动后会清理可识别的旧版 npm 启动缓存。Linux 直接运行全局包内的程序。独立下载的管理器、Claude Science 和项目数据均保留。若仍从旧快捷方式打开，请退出旧实例，运行 `cs-manager` 并核对窗口标题。

也可以等任务结束、停止自定义后台并退出管理器后，在终端更新。

```sh
cs-manager self-update
cs-manager --version
cs-manager
```

`cs-manager self-update` 更新全局 npm 包。`cs-manager install` 安装或更新的是 Claude Science。独立下载的管理器不会被 npm 覆盖。

<details>
<summary>从旧包 @cretu/cs-manager 迁移，或使用离线安装包</summary>

通过旧版本地安装包全局安装的用户需手动切换一次包名。先保留旧安装包，在空目录运行 `npm pack @zhuyan-tech/cs-manager@latest --ignore-scripts`，或从 [GitHub Releases](https://github.com/ZhuYanTech/CS-Manager/releases) 下载管理器 `.tgz` 并核对同一发布的 `SHA256SUMS`。

如需同时离线安装 Claude Science，可使用 [GitHub v1.6.0](https://github.com/ZhuYanTech/CS-Manager/releases/tag/v1.6.0) 保留的完整 `.tgz`（约 350 MB），或为轻量包[预备对应平台的原包](docs/local-workspace.md#原包校验与离线安装)。**v1.6.0 的 GitHub 完整包与 npm 轻量包同名，大小和校验值不同。**

确认文件就绪后完全退出管理器。在安装包所在目录执行以下命令，按实际版本替换文件名。首次离线安装可跳过卸载步骤。

```sh
npm uninstall --global --ignore-scripts @cretu/cs-manager
npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.6.0.tgz
cs-manager --version
```

</details>

## 使用 ChatGPT 订阅

1. **确认主机登录**。如果主机上的官方 Codex 已能识别 ChatGPT 账号，直接使用即可。仅在浏览器登录 ChatGPT 或只配置 API Key 无法提供订阅登录。管理器使用当前用户的默认 Codex 目录。
2. **配置订阅**。在首页切到「自定义模式」，管理器会检查已配置的模型。若显示「暂无可用模型」，点「前往设置」或顶部「系统配置」，在「模型配置」→「ChatGPT」点「测试连接」。选好模型和推理强度后，点「设为首选」。
3. **打开项目**。点顶部「自定义模式」，从按来源分组的下拉列表选择首选模型。Mac 可启动 APP 或网页端。Windows 和 Linux 点「启动自定义模式」。Windows 需要先选好 WSL2 发行版。
4. **切换配置**。保持管理器运行。「重新打开」沿用当前后台。要更换首选模型或发行版，请等任务结束后停止自定义后台，再按新配置启动。

**Windows 无需在 WSL2 中安装或登录 Codex。** 订阅请求由 Windows 主机上的 Codex 处理。管理器通过进程管道与 WSL2 通信，不复制 ChatGPT 凭据，也不在主机额外开放模型端口。Linux 直接使用运行管理器的桌面用户的 Codex。

**绿点表示最近一次成功读取模型目录。** 测速包含获取目录的时间，不发测试对话。额度信息由账号返回，单个模型的推理权限、图片能力和生成速度需要实际使用才能确认。

### 连接测速与模型列表

- **自定义 API** 在「模型库」选择 API 类型，填写 Base URL 和所需的 API Key，点「获取模型」。支持 Anthropic Messages、OpenAI Chat Completions 和 OpenAI Responses。远程接口使用 HTTPS，本机回环地址可使用 HTTP。
- **Magpie** 启动本机网关，点「自动检测」。默认地址为 `http://127.0.0.1:3425/v1`。按需填写网关密钥后获取模型。
- **图片和工具** 选用支持图片的模型后，发送给模型的内容可能包含附件和工具生成的图表。工具审批和执行由 Claude Science 负责。详见[图片与文档](docs/local-workspace.md#图片与文档)。

API Key 和网关密钥仅保留在管理器内存中。退出后需重新填写。升级或备份项目前请先停止后台，连同数据库和原始加密密钥一起保存。参见[数据与备份](docs/local-workspace.md#数据与备份)和[常见问题](docs/local-workspace.md#常见问题)。

## 安装与启动 Claude Science

两种模式都使用 **0.1.76，构建 `806773b6`**。安装检测在本机完成，不依赖官方更新清单。升级前请保存工作，退出旧应用并停止后台。确认后只更新程序，保留项目。遇到无法验证或更高版本的安装时，请先检查现有文件，管理器不会自动降级。

安装时先查找[本机原包或离线分片](docs/local-workspace.md#原包校验与离线安装)，缺少时从 npm 的 `@zhuyan-tech/cs-runtime` 获取固定版本。若 npm 无法连接，可从官方固定地址下载。Windows 和 Linux 共用 Linux x64 原包。文件大小或 SHA-256 校验失败会停止安装。系统依赖、登录和远程模型可能仍需联网。

### macOS

管理器优先使用已通过签名和指纹校验的 0.1.76。升级旧版官方应用时，会在安装目录旁的 `.cs-manager-backups` 保留应用备份。安装后在首页选择「原生模式」或「自定义模式」，再启动 APP 或网页端。

### Linux 与 Windows

**Windows** 打开 EXE 后会自动检测环境。未就绪时，先在「环境准备」页选择发行版并点「开始准备」。三项检查通过后，管理器自动显示原生模式、自定义模式和系统配置。

1. **WSL2**。检查虚拟机平台和 WSL 状态。启用系统组件时需确认 Windows 管理员授权。若系统要求重启，保存工作并重启 Windows，再用同一账户打开管理器继续。
2. **Ubuntu 和依赖**。可复用已有的 WSL2 Ubuntu 或 Debian。没有可用发行版时，管理器自动安装 Ubuntu 24.04，并确认已注册。管理器优先使用已有的默认普通用户。标准名称的 Ubuntu 若尚未初始化，会自动创建并验证专用普通用户 `csmanager`，无需输入用户名或密码。该账户的密码已锁定，没有 sudo 权限。已有发行版的默认用户保持不变。检查可能唤醒已停止的发行版。
3. **Claude Science**。依赖就绪后，管理器获取并校验安装包，传入所选发行版，安装到普通用户的 `~/.local/share/cs-manager/bin`，最后复核版本。

如果安装中断，重新打开 CS Manager 会检查注册和用户状态并接着准备，也可在当前页面点「重试」。不需要单独打开 Ubuntu。遇到无关的同名账户或目录时，管理器会停止写入并保留原数据。可用 PowerShell 的 `wsl.exe --list --verbose` 核对发行版名称和 WSL 版本。「取消准备」只清除续装记录，保留已安装的组件和项目。

- **Linux** 在桌面会话中以普通用户确认安装。程序默认安装到 `~/.local/share/cs-manager/bin`，也支持 `XDG_DATA_HOME`。Ubuntu 和 Debian 可按提示安装 bubblewrap ≥ 0.8 和 socat。其他发行版请用系统包管理器安装。桌面界面需要 GTK 3，打开项目需要默认浏览器。
- **官方登录** 在首页选择「原生模式」后打开浏览器。关闭浏览器后后台可能继续运行，结束任务后可点「停止 CS 后台」。这与自定义模式的「停止自定义后台」分别控制两个服务。

### 常用命令

| 命令 | 用途 |
| --- | --- |
| `cs-manager check-update` | 检查 Claude Science 安装和版本 |
| `cs-manager install` | 安装或更新至官方独立版 0.1.76，Windows 使用 WSL2 |
| `cs-manager launch` | 启动原生模式，Windows 可用 `cs-manager launch "Ubuntu-24.04"` 选择发行版 |
| `cs-manager launch-local` | 打开原生网页端 |
| `cs-manager start` / `cs-manager stop` | 在 Mac 或 Linux 上启动或停止官方后台，适用于无桌面的 Linux |

## 构建与验证

在 Apple Silicon Mac 上使用 `go.mod` 指定的 Go 版本、Node.js 和 jq。只构建 Mac 应用可运行 `make build`。单独构建 Windows 版请用 `make windows`，它会先编译并嵌入 WSL2 组件。另见 [PowerShell 构建步骤](resources/wsl/README.md)。

```sh
make test
make package
(cd npm && npm pack --pack-destination ../dist)
CS_MANAGER_TARBALL="$PWD/dist/zhuyan-tech-cs-manager-$(cat VERSION).tgz" node --test npm/test/*.test.js
```

Mac 应用位于 `dist/CS Manager.app`，各平台分发文件位于 `npm/assets/`。打包前会检查版本号、目标架构和 Windows 包内的 WSL2 组件。[本机复测](docs/local-workspace.md#在本机复测)涵盖只读目录检测、Linux 与 WSL2 转发测试、Mac 安装及项目回归。

## 发布与更新

`main` 推送和拉取请求触发[三平台检查](.github/workflows/ci.yml)。仅改 Markdown 时跳过，同一分支或拉取请求只保留最新检查。日常检查不打正式包。

仅每周二、五的定时任务使用官方 0.1.76 实测 Linux 安装、后台启停、自定义模式和 WSL2 转发程序。日常检查无需下载原包。

Claude Science 分片由独立的 `@zhuyan-tech/cs-runtime` 包保存，详见[分片与打包步骤](docs/local-workspace.md#验证分片与离线安装)。Git 不跟踪分片，发布管理器时无需重新打包或发布这些文件。

### 发布新版本

从 v1.6.0 之后的版本起，GitHub 和 npm 默认共用同一份轻量管理器包。GitHub v1.6.0 保留原始离线包、三个平台的独立程序和 `SHA256SUMS`。

1. 同步更新 `VERSION` 和 `npm/package.json`，在 `docs/releases/<版本号>.md` 添加说明，合入 `main`。由仓库管理员给该提交推送 `vX.Y.Z` 标签。
2. [Release](.github/workflows/release.yml) 按队列逐个发布。校验标签、提交来源和版本后，macOS 构建三平台程序并打一次包。三端离线安装同一份 `.tgz`，核对启动器和版本。
3. 从该包提取独立下载文件，在 GitHub Release 草稿中核对全部文件与 `SHA256SUMS` 后公开。npm 受信发布者通过 OIDC 将同一份 `@zhuyan-tech/cs-manager` 发布到 `next`。
4. 独立只读任务从公共 npm 注册表下载，核对 SHA-256、npm 完整性和隔离安装后的版本。注册表同步期间最多等待约 15 分钟。验证通过后，工作流通过 OIDC 将 `latest` 指向已验证的版本，管理器随后可检测到更新。

本仓库已开启两阶段发布（`NPM_TWO_PHASE=true`）。npm 的 `release.yml` [受信发布者](https://docs.npmjs.com/trusted-publishers/#managing-dist-tags-with-trusted-publishing) 需同时允许 `npm publish` 和 `npm dist-tag`。迁移仓库时请保留上述设置，未设置变量的工作流会直接发布到 `latest`。

### 发布失败时

优先在原运行中选择 **Re-run failed jobs**。新工作流首次使用 `macos-26`，重试改用 `macos-15`，两者都检查 ARM64 架构。重跑旧标签仍沿用原工作流。同一次运行重试会复用已上传的安装包，保留期为 30 天。工作流补传缺失的文件，跳过摘要相同的版本。摘要冲突或版本回退时会停止，请核对原构建记录。

若 GitHub Release 已公开，可从 `main` 手动运行 Release，提供标签和从受信构建独立取得的 `.tgz` SHA-256。此路径校验并使用原包，按需补发、验证或完成 `latest` 切换，无需重新打标签。

只有同一版本需要单独构建 npm 发行包时才勾选 `npm_only`。此时仍需提供现有 GitHub Release 整包的 SHA-256，工作流会核对公开文件和版本，再从 `main` 构建并测试轻量包。此操作保留原标签和全部 GitHub 附件，无法覆盖 npm 已发布的版本。

### 托管 Mac 长时间无法分配时

仅在原发布已结束、没有可复用的构建产物且尚未公开发布时使用以下方式。先确认失败原因是执行器不可用。若测试报错，应先修复测试或代码。

1. 在可信的 Apple Silicon Mac 上，从待发布标签导出干净源码。运行 `make test`、`make package` 和 `(cd npm && npm pack --pack-destination ..)`。设置 `CS_MANAGER_TARBALL` 为生成的 `.tgz` 绝对路径，运行 `node --test npm/test/*.test.js`。通过后用 `shasum -a 256` 记录该文件的摘要。
2. 使用已有标签创建同名 GitHub Release 草稿，附上对应的更新说明，只上传上一步的 `.tgz`。保持草稿状态。
3. 在 `main` 手动运行 Release，传入标签和本地计算的 SHA-256，勾选 `from_draft`，不要勾选 `npm_only`。工作流核对草稿摘要、标签中的包清单、说明和启动脚本，运行 Windows 和 Linux 原生测试及离线安装，再补齐并校验附件。通过后自动公开 GitHub Release 并按原流程发布 npm。此路径不声明安装包由托管执行器构建。
