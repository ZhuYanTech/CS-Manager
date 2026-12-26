# CS Manager

Install CS Manager with Node.js 20 or later on macOS arm64, Linux x64, or Windows x64. Use a Node.js installation matching the target architecture.

```sh
npm install --global @cretu/cs-manager
cs-manager
```

On macOS, select a verified version and choose Original mode or Custom models on the launch screen or in the menu bar. Original mode opens the official desktop app. Custom models uses a separate desktop window with an isolated backend. In either mode, the web button opens your workspace in the system default browser. Click it again at any time to get a fresh link to the same running backend. The manager tracks the desktop app and backend independently of browser tabs.

Model Management queries loopback services and stores catalog entries on every platform. On macOS, the Custom models launch screen can also query remote HTTPS and key-protected endpoints; selecting an ID there updates that launch configuration. Catalog keys stay in memory and are cleared when the address changes.

Opening the isolated workspace requires verified Claude Science 0.1.76 and a local HTTP service that supplies its catalog without a key. You can sign in through the official Claude account flow. Version 0.1.76 provides no supported authorization for external inference. Even after sign-in, the isolated workspace cannot select an external model or run inference. It does not fall back to an official model or send it your prompt.

Use `cs-manager launch` to start the official macOS app and `cs-manager launch-local` to open its workspace in your default browser. Use `cs-manager start` and `cs-manager stop` to control the official background instance on macOS or Linux.

Run `cs-manager --version` to print the bundled app version. `cs-manager update` (also `cs-manager self-update`) explicitly runs `npm install --global @cretu/cs-manager@latest` for a global installation. Quit CS Manager from the menu bar or system tray and start it again to use the new version. Closing the window hides it when the tray is available. Arguments such as `update <version>` go directly to the app's CLI, with its standard streams and exit status.

The launcher sets `CS_MANAGER_NPM_MANAGED=1` for the app only when its package directory matches `@cretu/cs-manager` under the global module directory reported by the `npm` on `PATH`. It clears any inherited value on other launches. Local installs, `npx`, and linked source checkouts can run the app. To change their version, use the installation method that created them.

The npm package includes all three platform builds. Linux and Windows launch the bundled executable directly. On macOS, the CLI extracts the signed app on first launch under `~/Library/Caches/com.cretu.cs-manager.npm/<version>` using a private staging directory and an atomic rename. It verifies the macOS code signature before installing the cache entry and before executing the app. If a cached signature fails verification, quit the app and remove the affected version directory to extract a fresh copy on the next launch.

## Publishing

From the repository root, `make package` builds and signs `dist/CS Manager.app` and archives it with `ditto --keepParent`. Set `VERSION` and `npm/package.json` to the same version. Configure npm trusted publishing for GitHub Actions with owner `Cretu`, repository `CS-Manager`, and workflow filename `release.yml`. Pushing a matching `v<version>` tag runs CI, publishes the packed tarball with OIDC, and attaches the same macOS ZIP, Linux binary, Windows executable, and `SHA256SUMS` to the GitHub Release.
