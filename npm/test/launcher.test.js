const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const { createHash } = require('node:crypto');
const path = require('node:path');
const { execFile, execFileSync } = require('node:child_process');
const execute = require('node:util').promisify(execFile);
const { version } = require('../package.json');
const pkg = path.resolve(__dirname, '..');

test('packed global launcher extracts atomically, verifies reuse and routes updates', async (t) => {
  const work = fs.mkdtempSync(path.join(pkg, '.test-'));
  t.after(() => fs.rmSync(work, { recursive: true, force: true }));
  const env = { ...process.env, HOME: work, npm_config_offline: 'true', npm_config_update_notifier: 'false', npm_config_prefix: path.join(work, 'prefix'), npm_config_cache: path.join(work, 'npm-cache') };
  delete env.CS_MANAGER_ASSETS;
  const options = { cwd: pkg, env, encoding: 'utf8' };
  let tarball = process.env.CS_MANAGER_TARBALL;
  if (tarball === undefined) {
    const [packed] = JSON.parse(execFileSync('npm', ['pack', '--json', '--pack-destination', work], options));
    tarball = path.join(work, packed.filename);
  }
  assert.ok(path.isAbsolute(tarball), 'CS_MANAGER_TARBALL must be an absolute path');
  assert.equal(path.basename(tarball), `zhuyan-tech-cs-manager-${version}.tgz`);
  const entries = execFileSync('tar', ['-tzf', tarball], options).trimEnd().split('\n');
  assert.deepEqual(entries.sort(), [
    'README.md', 'bin/cs-manager.js', 'package.json',
    'assets/CS-Manager-darwin-arm64.zip', 'assets/cs-manager-linux-x64', 'assets/cs-manager-win32-x64.exe'
  ].map(file => 'package/' + file).sort());
  execFileSync('npm', ['install', '-g', '--ignore-scripts', '--offline', '--no-audit', '--no-fund', tarball], options);
  const bin = path.join(env.npm_config_prefix, 'bin/cs-manager');
  const launches = await Promise.all(Array.from({ length: 4 }, () => execute(bin, ['--version'], options)));
  for (const launch of launches) assert.equal(launch.stdout.trim(), version);
  const cache = path.join(work, 'Library/Caches/com.cretu.cs-manager.npm');
  const modules = execFileSync('npm', ['root', '--global'], options).trim();
  const installed = path.join(modules, '@zhuyan-tech/cs-manager');
  assert.equal(fs.existsSync(path.join(installed, 'assets/runtime')), false);
  const zip = path.join(installed, 'assets/CS-Manager-darwin-arm64.zip');
  const archive = fs.readFileSync(zip);
  const cacheKey = data => version + '-' + createHash('sha256').update(data).digest('hex');
  assert.deepEqual(fs.readdirSync(cache), [cacheKey(archive)]);
  assert.equal(fs.statSync(cache).mode & 0o777, 0o700);
  const app = path.join(cache, cacheKey(archive), 'CS Manager.app');
  assert.equal(execFileSync('/usr/bin/plutil', ['-extract', 'CFBundleShortVersionString', 'raw', '-o', '-', path.join(app, 'Contents/Info.plist')], options).trim(), version);

  // Preserve the package version while changing the zip comment. A corrupt
  // cache for the old build must never be used for the replacement archive.
  fs.appendFileSync(path.join(app, 'Contents/Info.plist'), '\n');
  await assert.rejects(execute(bin, ['--version'], options), error => error.code !== 0 && !error.stdout.trim());
  assert.equal(archive.readUInt32LE(archive.length - 22), 0x06054b50);
  const repacked = Buffer.concat([archive, Buffer.from('repacked')]);
  repacked.writeUInt16LE(8, archive.length - 2);
  fs.writeFileSync(zip, repacked);
  assert.equal(execFileSync(bin, ['--version'], options).trim(), version);
  assert.deepEqual(fs.readdirSync(cache).sort(), [cacheKey(archive), cacheKey(repacked)].sort());

  // All registry queries and installations below run against the fake CLI.
  const log = path.join(work, 'calls');
  fs.writeFileSync(path.join(work, 'npm'), `#!/bin/sh
case "$1" in
  root) printf '%s\n' "$GLOBAL_MODULES";;
  view)
    [ "$2" = "@zhuyan-tech/cs-manager@latest" ] || exit 1
    printf '%s' "$CS_MANAGER_ASSETS" > "$LOG.assets"
    if [ "$RELEASE" = E404 ]; then echo 'npm error code E404' >&2; exit 1; fi
    printf '"%s"\n' "$RELEASE";;
  install)
    printf '%s\n' "$CS_MANAGER_NPM_MANAGED" "$@" > "$LOG"
    if [ "$RELEASE" = 999.0.0 ]; then
      printf '%s\n' 'if (process.argv[2] !== "--version") process.exit(2); console.log("999.0.0");' > "$GLOBAL_MODULES/@zhuyan-tech/cs-manager/bin/cs-manager.js"
    fi
    printf '{"name":"@zhuyan-tech/cs-manager","version":"%s"}\n' "$RELEASE" > "$GLOBAL_MODULES/@zhuyan-tech/cs-manager/package.json";;
  *) exit 1;;
esac
`, { mode: 0o755 });
  const isolated = release => ({ ...options, env: { ...env, PATH: `${work}:${env.PATH}`, GLOBAL_MODULES: modules, CS_MANAGER_NPM_MANAGED: '1', RELEASE: release, LOG: log } });
  await assert.rejects(execute(path.join(pkg, 'bin/cs-manager.js'), ['update'], isolated('999.0.0')), /requires a global npm installation/);
  await assert.rejects(execute(bin, ['self-update'], isolated('E404')), /npm 尚未提供此包/);
  await assert.rejects(execute(bin, ['self-update'], isolated('0.0.0-stage')), /npm 尚未提供此包/);
  await assert.rejects(execute(bin, ['update'], isolated('x.y.z')), /无法确认/);
  const assets = path.join(installed, 'assets');
  const external = path.join(work, 'offline assets');
  for (const [release, override, expected] of [['0.0.1', '', assets], [version, 'relative', assets], [version, external, external]]) {
    const launch = isolated(release);
    if (override) launch.env.CS_MANAGER_ASSETS = override;
    assert.match(execFileSync(bin, ['update'], launch), /同版本或更高版本/);
    assert.equal(fs.readFileSync(log + '.assets', 'utf8'), expected);
  }
  assert.equal(fs.existsSync(log), false);
  // A changed package.json alone must not be mistaken for a successful update.
  await assert.rejects(execute(bin, ['self-update'], isolated('998.0.0')), /运行版本校验失败/);
  assert.match(execFileSync(bin, ['self-update'], isolated('999.0.0')), /已安装 CS Manager 999.0.0/);
  assert.deepEqual(fs.readFileSync(log, 'utf8').trim().split('\n'), [
    '1', 'install', '--global', '--ignore-scripts', '--registry=https://registry.npmjs.org', '@zhuyan-tech/cs-manager@999.0.0'
  ]);
});
