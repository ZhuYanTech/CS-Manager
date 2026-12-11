# CS Manager

Install CS Manager with Node.js 20 or later on macOS arm64, Linux x64, or Windows x64. Use a Node.js installation matching the target architecture.

```sh
npm install --global @cretu/cs-manager
cs-manager
```

Run `cs-manager --version` to print the bundled app version. `cs-manager update` (also `cs-manager self-update`) explicitly runs `npm install --global @cretu/cs-manager@latest` for a global installation. Start CS Manager again to use the new version. Arguments such as `update <version>` go directly to the app's CLI, with its standard streams and exit status.

The launcher sets `CS_MANAGER_NPM_MANAGED=1` for the app only when its package directory matches `@cretu/cs-manager` under the global module directory reported by the `npm` on `PATH`. It clears any inherited value on other launches. Local installs, `npx`, and linked source checkouts can run the app. To change their version, use the installation method that created them.

The npm package includes all three platform builds. Linux and Windows launch the bundled executable directly. On macOS, the CLI extracts the signed app on first launch under `~/Library/Caches/com.cretu.cs-manager.npm/<version>` using a private staging directory and an atomic rename. It verifies the macOS code signature before installing the cache entry and before executing the app. If a cached signature fails verification, quit the app and remove the affected version directory to extract a fresh copy on the next launch.

## Publishing

From the repository root, `make package` builds and signs `dist/CS Manager.app` and archives it with `ditto --keepParent`. Set `VERSION` and `npm/package.json` to the same version. Configure npm trusted publishing for GitHub Actions with owner `Cretu`, repository `CS-Manager`, and workflow filename `release.yml`. Pushing a matching `v<version>` tag runs CI, publishes the packed tarball with OIDC, and attaches the same macOS ZIP, Linux binary, Windows executable, and `SHA256SUMS` to the GitHub Release.
