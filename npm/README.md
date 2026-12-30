# CS Manager

CS Manager detects and manages Claude Science installations. The npm launcher requires Node.js 20 or later on Apple Silicon macOS, Linux x64, or Windows x64. Use a Node.js build for the target architecture.

## Install

For a new global installation, run the following commands once the package is available on the public registry.

```sh
npm install --global --ignore-scripts @zhuyan-tech/cs-manager
cs-manager --version
cs-manager
```

If npm reports E404, keep using your current version or install a trusted local tarball. You can also download a standalone app from [GitHub Releases](https://github.com/ZhuYanTech/CS-Manager/releases). npm updates leave standalone apps untouched.

### Migrate an old global installation

If you installed `@cretu/cs-manager` globally from a local tarball, switch packages once. The GitHub release of v1.5.3 had no corresponding public npm release under that name. The old launcher checks only the old package name.

Keep the old tarball for rollback. In an empty directory, run `npm pack @zhuyan-tech/cs-manager@1.5.4 --ignore-scripts` or copy a trusted new tarball into the directory. **Wait until you have the new file before uninstalling the old package.** Quit CS Manager from the menu bar or tray. Both packages provide the same `cs-manager` command, so remove the old package first. For a new offline installation, skip the uninstall command. Adjust the filename for your version.

```sh
npm uninstall --global --ignore-scripts @cretu/cs-manager
npm install --global --offline --ignore-scripts ./zhuyan-tech-cs-manager-1.5.4.tgz
cs-manager --version
```

To prepare a tarball from source on an Apple Silicon Mac, run `make package` at the repository root, then `cd npm && npm pack`. The npm tarball contains the manager. The official Claude Science archive is separate.

## Applications and model discovery

On macOS, **Native mode** (原生模式) opens the official Claude Science app or web interface and uses the official sign-in process.

**Custom mode** (自定义模式) requires the signed Claude Science 0.1.76 app. Version 1.5.3 restores the Projects interface, history and model selection used by CS Manager 1.4.4. Folder grants, tool approvals and file downloads are available in the same interface. The app and web view share one background service. Select a preferred model under the gear → 模型配置, return home and launch the app or web view. Custom mode uses your chosen provider without signing in to Claude or using Claude cloud entitlements. Each provider has its own access requirements.

Local Anthropic Messages endpoints that accept requests without a key, including compatible Magpie gateways, connect directly. For other sources, CS Manager runs an in-memory adapter connected to the Science project through a private local socket. Supported API types include Anthropic Messages, OpenAI Chat Completions and OpenAI Responses. Use HTTPS for remote endpoints. Loopback endpoints can use HTTP. ChatGPT connects through local Codex. Science handles tool execution and approvals. Tool support depends on the model and protocol.

Choose a model that supports image input to analyze images and tool-generated plots. ChatGPT and both OpenAI adapters send embedded images to the selected provider. The adapters accept up to 5 MiB per image and 32 MiB per request including encoded attachments and history. For PDFs, use a compatible API or send page images or text to ChatGPT.

Keep CS Manager running when using the adapter. After quitting, reopen CS Manager, reenter any required API or gateway key and restart the custom service. Stop the service before backing up the entire `~/Library/Application Support/CS Manager/escape-workspace/home/.claude-science/` directory, including the original database and encryption key. Native mode uses its own data.

Click the gear to open settings. Model configuration is the default page.

| Setting | Purpose |
| --- | --- |
| 返回首页 | Return to the mode selector and launch controls |
| 模型配置 | Check connections, measure elapsed time and retrieve model lists |
| 本机服务 | Configure a local Anthropic Messages service |
| 安装管理 | Detect, install, update or restore Claude Science, or use 打开 Claude to open Claude Desktop |
| 管理器更新 | Check for CS Manager updates on npm |

Model configuration supports custom APIs and a running local Magpie gateway. On macOS it also detects supported ChatGPT sign-ins via the signed Codex executable bundled with a local OpenAI app. The plan and quota depend on the account and the information returned. A green dot means the last catalog request succeeded. The displayed time includes catalog retrieval. These read-only checks send no chat messages and do not test inference access. API keys and gateway keys stay in memory until you quit the manager.

## Offline Claude Science installation on macOS

Keep the original arm64 ZIP for Claude Science 0.1.76, build `806773b6`. Place the unmodified file at the path below. Repacked archives and symbolic links cannot be used.

```text
~/Library/Application Support/CS Manager/archives/0.1.76-806773b6/Claude-Science-Desktop-darwin-arm64.zip
```

The original file is 207,663,498 bytes with SHA-256 `c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb`. Quit the standalone app and stop its background service, then run `cs-manager check-update` and `cs-manager install`. The manager checks the official feed first. If the feed is unavailable or points to the exact archived build, installation can use the verified local ZIP. The installer checks the signature, version and signing fingerprint before replacing the application. It refuses invalid manifests, damaged archives and downgrades. Native mode still requires official account access.

## Commands and updates

- `cs-manager --version` prints the bundled manager version.
- `cs-manager check-update` checks Claude Science. On macOS and Linux, `cs-manager install` installs or updates Claude Science. The macOS installer verifies the expected release again before making changes.
- `cs-manager launch` opens the official macOS application. `cs-manager launch-local` opens the local web interface. Use `cs-manager start` and `cs-manager stop` for the official background service on macOS or Linux.
- `cs-manager self-update` or `cs-manager update` updates a global npm installation of CS Manager. It checks the public registry, skips older or equal versions, and installs the exact newer version with lifecycle scripts disabled. Arguments such as `update <version>` go to the Claude Science CLI handler. After a manager update, quit CS Manager from the menu bar or tray and run `cs-manager` again. Closing the window alone can leave the previous process running.

The launcher sets `CS_MANAGER_NPM_MANAGED=1` for the app only when its package directory matches `@zhuyan-tech/cs-manager` under the global module directory reported by the `npm` on `PATH`. It clears any inherited value on other launches. Local installs, `npx`, and linked source checkouts can run the app. To change their version, use the installation method that created them.

The npm package includes all three platform builds. Linux and Windows launch the bundled executable directly. On macOS, the CLI extracts the signed app on first launch under `~/Library/Caches/com.cretu.cs-manager.npm/<version>-<archive-sha256>` using a private staging directory and an atomic rename. It verifies the macOS code signature before installing the cache entry and before executing the app. If a cached signature fails verification, quit the app and remove the affected cache directory to extract a fresh copy on the next launch.

## Publishing

From the repository root, `make package` builds and signs `dist/CS Manager.app` and archives it with `ditto --keepParent`. Set `VERSION` and `npm/package.json` to the same version. Configure npm trusted publishing for `@zhuyan-tech/cs-manager` with GitHub Actions owner `ZhuYanTech`, repository `CS-Manager`, and workflow filename `release.yml`. Pushing a matching `v<version>` tag runs CI. Once CI passes, separate jobs publish the tarball to npm using OIDC and attach the same tarball, macOS ZIP, Linux binary, Windows executable, and `SHA256SUMS` to the GitHub Release.
