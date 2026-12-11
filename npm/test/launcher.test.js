const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { execFile, execFileSync } = require('node:child_process');
const execute = require('node:util').promisify(execFile);
const { version } = require('../package.json');
const pkg = path.resolve(__dirname, '..');

test('packed global launcher extracts atomically, verifies reuse and routes updates', async (t) => {
  const work = fs.mkdtempSync(path.join(pkg, '.test-'));
  t.after(() => fs.rmSync(work, { recursive: true, force: true }));
  const env = { ...process.env, HOME: work, npm_config_prefix: path.join(work, 'prefix'), npm_config_cache: path.join(work, 'npm-cache') };
  const options = { cwd: pkg, env, encoding: 'utf8' };
  const [packed] = JSON.parse(execFileSync('npm', ['pack', '--json', '--pack-destination', work], options));
  assert.deepEqual(packed.files.map(f => f.path).filter(name => name.startsWith('assets/')).sort(), [
    'assets/CS-Manager-darwin-arm64.zip', 'assets/cs-manager-linux-x64', 'assets/cs-manager-win32-x64.exe'
  ]);
  execFileSync('npm', ['install', '-g', '--offline', '--no-audit', '--no-fund', path.join(work, packed.filename)], options);
  const bin = path.join(env.npm_config_prefix, 'bin/cs-manager');
  const launches = await Promise.all(Array.from({ length: 4 }, () => execute(bin, ['--version'], options)));
  for (const launch of launches) assert.equal(launch.stdout.trim(), version);
  const cache = path.join(work, 'Library/Caches/com.cretu.cs-manager.npm');
  assert.deepEqual(fs.readdirSync(cache), [version]);
  assert.equal(fs.statSync(cache).mode & 0o777, 0o700);
  const app = path.join(cache, version, 'CS Manager.app');
  assert.equal(execFileSync('/usr/bin/plutil', ['-extract', 'CFBundleShortVersionString', 'raw', '-o', '-', path.join(app, 'Contents/Info.plist')], options).trim(), version);

  // Only simulate the registry-changing command. Ask the real npm for its global root.
  const modules = execFileSync('npm', ['root', '--global'], options).trim();
  fs.writeFileSync(path.join(work, 'npm'), '#!/bin/sh\nif [ "$1" = root ]; then printf "%s\\n" "$GLOBAL_MODULES"; else printf "%s\\n" "$CS_MANAGER_NPM_MANAGED" "$@"; fi\n', { mode: 0o755 });
  const isolated = { ...options, env: { ...env, PATH: `${work}:${env.PATH}`, GLOBAL_MODULES: modules, CS_MANAGER_NPM_MANAGED: '1' } };
  assert.deepEqual(execFileSync(bin, ['update'], isolated).trim().split('\n'), ['1', 'install', '--global', '@cretu/cs-manager@latest']);
  await assert.rejects(execute(path.join(pkg, 'bin/cs-manager.js'), ['update'], isolated), /requires a global npm installation/);
  fs.appendFileSync(path.join(app, 'Contents/Info.plist'), '\n');
  await assert.rejects(execute(bin, ['--version'], options), error => error.code !== 0 && !error.stdout.trim());
});
