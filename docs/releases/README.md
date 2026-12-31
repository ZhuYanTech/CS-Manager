# 版本记录与升级指南

[安装最新版](../../README.md#安装和更新-cs-manager) · [下载已发布的程序](https://github.com/ZhuYanTech/CS-Manager/releases) · [备份项目](../local-workspace.md#数据与备份)

**CS Manager 和 Claude Science 各自有版本号。** 窗口标题或 `cs-manager --version` 显示管理器版本。`cs-manager check-update` 检查 Claude Science。CS Manager 1.6.x 使用 Claude Science 0.1.76，构建号为 `806773b6`。

## 从旧版升级

先保存工作，等任务结束，停止自定义后台并完全退出旧管理器。若用管理器内的「更新并重启」，保持窗口打开即可。

| 你遇到的情况 | 升级后怎么做 |
| --- | --- |
| Windows 1.6.1 提示 Ubuntu 尚未就绪，重启后仍没装好 | 用新版打开「环境准备」，选原发行版或 Ubuntu 24.04，按提示开始或继续准备。仅在显示「等待重启」时重启 Windows。[查看各阶段](../../README.md#windows-环境准备) |
| Mac 的 Modal 任务报 `helper found itself unconfined` | 停止旧自定义后台后用新版启动，运行组件会重建。保留项目和密钥，无需关闭沙箱 |
| 旧快捷方式仍打开旧版 | 退出托盘或菜单栏中的旧实例。独立程序请打开新文件，npm 用户请运行 `cs-manager` 并核对窗口标题 |
| 想从完整离线包升级 | 保留原包和项目备份。新版轻量包可读取[本地归档](../local-workspace.md#本机归档目录)，无需为了安装 Science 回退管理器 |

## 版本索引

以下记录按管理器版本倒序排列。单版说明保留发布时的菜单名称，当前操作以[使用说明](../../README.md)为准。

| 版本 | 主要变化 | 使用时留意 |
| --- | --- | --- |
| [1.6.3](1.6.3.md) | 按功能整理代码，拆分安装、排错、开发和发布文档 | 沿用现有项目、配置和 Claude Science 0.1.76，无需重新初始化 Ubuntu |
| [1.6.2](1.6.2.md) | Windows 独立准备页、Ubuntu 自动注册和初始化。Mac 修复 Modal 沙箱与内置登录流程 | Windows 需在主机上打开管理器，Mac 升级后重新启动自定义后台 |
| [1.6.1](1.6.1.md) | 统一顶部导航、记忆外观、适配紧凑窗口 | 更新入口在「系统配置」→「系统更新」 |
| [1.6.0](1.6.0.md) | 固定 Science 0.1.76，按需获取和校验原包，首页按来源列出模型 | GitHub 保留完整离线包，npm 同名包只含管理器 |
| [1.5.6](1.5.6.md) | Windows 和 Linux 支持主机上的 ChatGPT 订阅 | Windows 在主机登录 Codex，WSL2 内无需复制凭据 |
| [1.5.5](https://github.com/ZhuYanTech/CS-Manager/releases/tag/v1.5.5) | 图片输入、结构预览校验、工作区文件下载 | 查看[附件限制](../local-workspace.md#图片与文档)和[下载行为](../local-workspace.md#文件夹授权和下载) |
| [1.5.4](https://github.com/ZhuYanTech/CS-Manager/releases/tag/v1.5.4) | 仓库与 npm 包迁移到 ZhuYanTech | 仍在使用 `@cretu/cs-manager` 时按下方步骤迁移 |

## 迁移旧 npm 包

新旧包都提供 `cs-manager` 命令。先保留旧安装包，再在空目录下载新版。Windows 用户在 Windows PowerShell 中执行。

```sh
npm pack @zhuyan-tech/cs-manager@latest --ignore-scripts
```

也可从 [GitHub Releases](https://github.com/ZhuYanTech/CS-Manager/releases) 下载管理器 `.tgz`，并用同一发布的 `SHA256SUMS` 核对。确认新文件已就绪且旧管理器已退出后，按实际文件名替换下面的示例。首次安装无需卸载旧包。

```sh
npm uninstall --global --ignore-scripts @cretu/cs-manager
npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.6.3.tgz
cs-manager --version
```

## 离线安装

新装建议使用最新管理器，另放置[当前平台的官方原包](../local-workspace.md#原包校验与离线安装)。[GitHub v1.6.0](https://github.com/ZhuYanTech/CS-Manager/releases/tag/v1.6.0) 保留了约 350 MB 的历史整包，包含两种平台的原包分片。它与 npm 的 1.6.0 轻量包**文件名相同，校验值不同**。使用整包时请按上方离线安装命令换成实际文件名。WSL2、Ubuntu、Linux 依赖和模型服务需另行准备。
