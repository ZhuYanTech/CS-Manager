# 发布 CS Manager

面向仓库维护者。用户更新应用请看[升级与迁移](releases/README.md)，本机构建和测试见[开发指南](development.md)。

## 发布前检查

- 从干净的工作区运行[构建与验证](development.md#构建与验证)，避免旧的 npm 资源混入本次打包。
- 对照 `VERSION`、`npm/package.json` 和本次发布说明确认版本。发布说明要写明受影响的平台、是否要停止后台、项目和配置是否需要迁移。
- 普通管理器更新沿用当前 Claude Science 原包。变更原包时要同步核对程序指纹、资源适配测试、[校验值](local-workspace.md#官方原包与校验值)和离线安装路径。

## 持续集成

`main` 推送和拉取请求触发[三平台检查](../.github/workflows/ci.yml)。仅改 Markdown 时跳过，同一分支或拉取请求只保留最新检查。日常检查不打正式包。

每周二、五的定时任务使用官方 0.1.76 实测 Linux 安装、后台启停、自定义模式和 WSL2 转发程序。日常检查无需下载原包。

Claude Science 分片由独立的 `@zhuyan-tech/cs-runtime` 包保存，详见[分片与打包步骤](development.md#验证分片与离线安装)。Git 不跟踪分片，发布管理器时无需重新打包或发布这些文件。

## 发布新版本

从 v1.6.1 起，GitHub 和 npm 默认共用同一份轻量管理器包。GitHub v1.6.0 保留原始离线包、三个平台的独立程序和 `SHA256SUMS`。

1. 同步更新 `VERSION` 和 `npm/package.json`，在 `docs/releases/<版本号>.md` 添加说明，更新[版本索引](releases/README.md)，合入 `main`。由仓库管理员给该提交推送 `vX.Y.Z` 标签。
2. [Release](../.github/workflows/release.yml) 按队列逐个发布。校验标签、提交来源和版本后，macOS 构建三平台程序并打一次包。三端离线安装同一份 `.tgz`，核对启动器和版本。
3. 从该包提取独立下载文件，在 GitHub Release 草稿中核对全部文件与 `SHA256SUMS` 后公开。npm 受信发布者通过 OIDC 将同一份 `@zhuyan-tech/cs-manager` 发布到 `next`。
4. 独立只读任务从公共 npm 注册表下载，核对 SHA-256、npm 完整性和隔离安装后的版本。注册表同步期间最多等待约 15 分钟。验证通过后，工作流通过 OIDC 将 `latest` 指向已验证的版本，管理器随后可检测到更新。

要启用两阶段发布，仓库变量应为 `NPM_TWO_PHASE=true`。npm 的 `release.yml` [受信发布者](https://docs.npmjs.com/trusted-publishers/#managing-dist-tags-with-trusted-publishing) 需同时允许 `npm publish` 和 `npm dist-tag`。迁移仓库时请保留上述设置，未设置该变量时工作流会直接发布到 `latest`。

## 发布失败时

优先在原运行中选择 **Re-run failed jobs**。首次构建使用 `macos-26`，重试改用 `macos-15`，两者都检查 ARM64 架构。重跑旧标签仍沿用原工作流。同一次运行重试会复用已上传的安装包，保留期为 30 天。工作流补传缺失的文件，跳过摘要相同的版本。摘要冲突或版本回退时会停止，请核对原构建记录。

若 GitHub Release 已公开，可从 `main` 手动运行 Release，提供标签和从受信构建独立取得的 `.tgz` SHA-256。此路径校验并使用原包，按需补发、验证或完成 `latest` 切换，无需重新打标签。

只有同一版本需要单独构建 npm 发行包时才勾选 `npm_only`。此时仍需提供现有 GitHub Release 整包的 SHA-256，工作流会核对公开文件和版本，再从 `main` 构建并测试轻量包。此操作保留原标签和全部 GitHub 附件，无法覆盖 npm 已发布的版本。

## 托管 Mac 长时间无法分配时

仅在原发布已结束、没有可复用的构建产物且尚未公开发布时使用以下方式。先确认失败原因是执行器不可用。若测试报错，应先修复测试或代码。

1. 在可信的 Apple Silicon Mac 上，从待发布标签导出干净源码。运行 `make test`、`make package` 和 `(cd npm && npm pack --pack-destination ..)`。设置 `CS_MANAGER_TARBALL` 为生成的 `.tgz` 绝对路径，运行 `node --test npm/test/*.test.js`。通过后用 `shasum -a 256` 记录该文件的摘要。
2. 使用已有标签创建同名 GitHub Release 草稿，附上对应的更新说明，只上传上一步的 `.tgz`。保持草稿状态。
3. 在 `main` 手动运行 Release，传入标签和本地计算的 SHA-256，勾选 `from_draft`，不要勾选 `npm_only`。工作流核对草稿摘要、标签中的包清单、说明和启动脚本，运行 Windows 和 Linux 原生测试及离线安装，再补齐并校验附件。通过后自动公开 GitHub Release 并按原流程发布 npm。此路径不声明安装包由托管执行器构建。
