# CS Manager

Install and launch **Claude Science 0.1.76**, the last supported standalone release. Use its native sign-in or open Projects with a model from your existing ChatGPT subscription. On macOS you can also use a custom API or a local Magpie gateway in Projects.

[Standalone downloads](https://github.com/ZhuYanTech/CS-Manager/releases/latest) · [Upgrade guide](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/releases/README.md) · [Project backups](#back-up-custom-projects)

## Install and update

Use Node.js 20 or later for your platform and CPU. **On Windows, run these commands on the Windows host**, for example in PowerShell. Claude Science runs inside WSL2.

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

The manager package includes the launcher and all three manager builds. Installing or updating it does not download Claude Science. No npm sign-in is required.

### First launch

On Windows, the **环境准备** page checks WSL2, Ubuntu or Debian, and Claude Science. Click **开始准备** to install missing components. If Windows requests a restart, reopen CS Manager with the same Windows account afterwards. Ubuntu setup runs in the background, including after an interrupted installation. The manager uses the existing ordinary default account when available. For an uninitialized Ubuntu distribution with a standard name, it creates a password-locked `csmanager` account without sudo privileges. No Ubuntu terminal, username or password is required. Existing distributions keep their default user. Once the checks pass, both launch modes are available.

On macOS and Linux, click **一键安装** to install Science or **一键更新** to upgrade an older release. Before updating on any platform, save your work and stop any running Science service.

Only after confirmation does the manager look for a local installer. If needed, it fetches the pinned `@zhuyan-tech/cs-runtime` files for your platform, falling back to Anthropic's fixed download URL if npm is unreachable. Windows and Linux share the Linux x64 executable. Installation stops if the file size or SHA-256 fails verification. See the [original files and checksums](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/local-workspace.md#原包校验与离线安装).

### Update CS Manager

The window title shows the running version. By default the manager checks npm's `latest` tag at startup and briefly shows the result on the home page. Select **系统配置** in the top bar. Under **系统更新**, use **更新日志** to read release notes, disable **自动检查更新** or run **检查更新** manually.

When an update is available, save your work, let tasks finish and stop the custom service. Choose **更新并重启** to update the global npm package. The manager verifies the installed package and the version reported by its launcher before restarting. If the update is already installed, choose **立即重启**.

On macOS and Windows, the new npm-managed instance removes recognized older versions from its launcher cache. Linux runs directly from the global npm package. Separately downloaded copies, Claude Science and project data stay in place. If an old shortcut still opens the old version, quit that instance and launch `cs-manager`.

For a terminal update, quit CS Manager from the menu bar or tray first. Closing the window may leave it running.

```sh
cs-manager self-update
cs-manager --version
cs-manager
```

The `self-update` command updates the global npm installation with lifecycle scripts disabled. For a local install, `npx` or a [standalone download](https://github.com/ZhuYanTech/CS-Manager/releases), update through the original installation method.

## Choose a mode

The top bar switches between **原生模式**, **自定义模式** and **系统配置**. In either launch mode, use the icons on the right to follow the system appearance or choose light or dark mode. CS Manager remembers the selection.

**Native mode** (原生模式) opens the official Claude Science app or browser interface and requires the usual Claude sign-in and access.

**Custom mode** (自定义模式) requires a verified installation of Claude Science 0.1.76. Projects uses your selected model provider without requiring a Claude sign-in or using Claude cloud entitlements. The provider's access requirements and usage limits still apply.

| Desktop host | Claude Science in custom mode | Model sources in Projects |
| --- | --- | --- |
| macOS 13+ on Apple Silicon | Signed macOS app or browser | ChatGPT, custom API, Magpie |
| Windows x64 | Linux x64 CLI in the selected WSL2 distribution, opened in the Windows browser | ChatGPT via Windows Codex |
| Linux x64 | Linux x64 CLI, opened in the desktop browser | ChatGPT via the current Linux user's Codex |

Windows and Linux also support catalog checks for custom APIs and Magpie. Linux and WSL2 require a working sandbox, including `bubblewrap` and `socat`. Use a regular Linux user. The Linux GUI needs a desktop session and GTK 3.

## Use an existing ChatGPT subscription

1. Make sure the official Codex client can use your ChatGPT sign-in on the **desktop host**. On macOS the manager checks the signed Codex executable bundled with ChatGPT or Codex. Windows uses the host sign-in, so WSL2 needs no Codex installation or login. On Linux use the same Linux account that runs CS Manager.
2. Select **自定义模式** on the home page. If no models are available, click **前往设置** or select **系统配置** in the top bar. Under **模型配置 → ChatGPT**, click **测试连接** to refresh the catalog. Choose a model and reasoning effort, then click **设为首选**.
3. Switch back to **自定义模式** and select a model from the drop-down grouped by provider. On macOS launch the app or browser. On Windows and Linux click **启动自定义模式**. Windows users should first select the WSL2 distribution containing Science.
4. Keep CS Manager running. To change the preferred model or distribution, let tasks finish, stop the custom service and reopen it with the new settings.

A **green dot** means the last model catalog request succeeded. The elapsed time includes fetching the catalog. Checks send no chat messages and cannot verify generation speed, model permissions or image support. Plan and quota details appear when available.

The Windows helper carries requests over private process pipes. Codex and its credentials stay on the host. During actual use, the selected provider receives conversation content, including embedded images and relevant tool results. Claude Science handles tool approval and execution.

## Troubleshooting

- **Windows reports no installed distributions** — Open the current manager under the same Windows account. Select **开始准备** or **继续准备**. The manager checks registration before initializing Ubuntu. Use **重试** after an interruption. See [Windows setup and recovery](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/local-workspace.md#windows-环境准备).
- **Modal reports `helper found itself unconfined` on macOS** — Save your work and stop the custom service. Upgrade to 1.6.2 or later and relaunch custom mode to rebuild the runtime while keeping your projects.
- **No ChatGPT models** — Check the default account in the host's official Codex client, then retry **测试连接**. A browser session or API key alone is insufficient. See [supported installation locations](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/local-workspace.md#chatgpt).
- **Claude asks you to sign in** — Select **自定义模式** at the top of the home page and choose a ChatGPT model. **原生模式** uses the official sign-in.
- **Image or PDF rejected** — Choose an image-capable model. The ChatGPT and OpenAI adapters allow up to 5 MiB per image and 32 MiB per request, including encoded attachments and history. For ChatGPT, send page images or extracted text from PDFs.
- **Custom API on macOS** — Choose Anthropic Messages, OpenAI Chat Completions or OpenAI Responses. Use HTTPS for remote endpoints. Loopback endpoints can use HTTP. API and gateway keys stay in memory, so reenter them after quitting.
- **Offline install** — [GitHub v1.6.0](https://github.com/ZhuYanTech/CS-Manager/releases/tag/v1.6.0) retains a complete `.tgz` (about 350 MB) with both Science installers. Verify it against that release's `SHA256SUMS`, then run `npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.6.0.tgz`. The smaller npm archive has the same filename but a different checksum. For a lightweight manager package, [stage the original installer locally](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/local-workspace.md#原包校验与离线安装). Prepare system dependencies such as WSL2 and Ubuntu before going offline.
- **Migrating from `@cretu/cs-manager`** — Obtain the new archive first and keep the old one for rollback. Both packages provide the same command. Quit the manager, run `npm uninstall --global --ignore-scripts @cretu/cs-manager`, then install the downloaded manager package. See the [migration steps](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/releases/README.md#迁移旧-npm-包).
- **macOS cache signature error** — Quit CS Manager and remove only the affected version directory under `~/Library/Caches/com.cretu.cs-manager.npm/`. The launcher extracts and verifies the signed app again on the next start.

## Back up custom projects

Native and custom modes use separate data directories. Stop the custom service before copying the **entire** directory, including the database and original encryption key.

| System | Custom project data |
| --- | --- |
| macOS | `~/Library/Application Support/CS Manager/escape-workspace/home/.claude-science/` |
| Linux or the selected WSL2 distribution | `~/.cs-manager/science/home/.claude-science/` |

See the [project guide](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/local-workspace.md) for offline installation, attachments and model configuration.

## Command reference

| Command | Purpose |
| --- | --- |
| `cs-manager --version` | Print the manager version |
| `cs-manager self-update` | Update the global npm manager package |
| `cs-manager check-update` | Check the Claude Science installation |
| `cs-manager install` | Install or upgrade to Claude Science 0.1.76 on macOS, Linux or Windows via WSL2 |
| `cs-manager launch` | Open native Claude Science |
| `cs-manager launch "Ubuntu-24.04"` | Open native Science in a named WSL2 distribution |
| `cs-manager launch-local` | Open the native browser interface |
| `cs-manager start` / `cs-manager stop` | Manage the native service on macOS or Linux |

See the [build and test guide](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/development.md) and [release workflow](https://github.com/ZhuYanTech/CS-Manager/blob/main/docs/releasing.md).
