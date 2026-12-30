import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';

const registry = 'https://registry.npmjs.org';
const name = '@zhuyan-tech/cs-manager';
const metadata = registry + '/@zhuyan-tech%2fcs-manager';
const stable = /^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/;
const sha256 = data => createHash('sha256').update(data).digest('hex');
const integrity = data => 'sha512-' + createHash('sha512').update(data).digest('base64');

function checkVersion(info, version, staged) {
  assert.equal(info.name, name);
  const tags = info['dist-tags'];
  const target = version.split('.').map(Number);
  for (const tag of staged && tags.next ? ['latest', 'next'] : ['latest']) {
    assert.match(tags[tag], stable);
    const diff = tags[tag].split('.').map((n, i) => Number(n) - target[i]).find(n => n !== 0);
    assert.ok(diff === undefined || diff < 0, 'Refusing to roll back ' + tag + ' from ' + tags[tag] + ' to ' + version);
  }
  return tags.latest;
}

// Only public reads are retried. A publish with an ambiguous outcome must never be repeated blindly.
async function read(url, binary = false) {
  const response = await fetch(url, { signal: AbortSignal.timeout(binary ? 240000 : 60000), redirect: 'error' });
  if (!response.ok) throw new Error('GET ' + url + ' returned ' + response.status);
  return binary ? Buffer.from(await response.arrayBuffer()) : response.json();
}

async function waitFor(probe, pause, attempts = Infinity) {
  const end = Date.now() + 15 * 60_000;
  for (let delay = 5; ; delay = Math.min(60, delay * 2)) {
    try {
      return await probe();
    } catch (error) {
      if (error instanceof assert.AssertionError || --attempts <= 0 || Date.now() + delay * 1000 > end) throw error;
      console.warn(error.message + '. Retrying in ' + delay + 's');
      await pause(delay * 1000);
    }
  }
}

function install(bytes, version) {
  const dir = mkdtempSync(join(tmpdir(), 'cs-manager-verify-'));
  try {
    const file = join(dir, 'package.tgz');
    writeFileSync(file, bytes);
    const opts = { cwd: dir, encoding: 'utf8', timeout: 180000, env: {
      ...process.env, HOME: dir, npm_config_cache: join(dir, 'cache'), npm_config_prefix: dir
    } };
    execFileSync('npm', ['install', '--global', '--offline', '--ignore-scripts', '--no-audit', '--no-fund', file], opts);
    assert.equal(execFileSync(join(dir, 'bin/cs-manager'), ['--version'], opts).trim(), version);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

export async function run(action, env, {
  get = read, pause = sleep, smoke = install,
  npm = args => execFileSync('npm', [...args, '--registry=' + registry], { stdio: 'inherit' })
} = {}) {
  const version = env.TAG.slice(1);
  assert.equal(env.TAG[0], 'v');
  assert.match(version, stable);
  const staged = env.TWO_PHASE === 'true';
  // Keep preflight within its five-minute timeout even on a slow registry.
  const readMetadata = () => waitFor(() => get(metadata), pause, 3);
  if (action === 'check') {
    checkVersion(await readMetadata(), version, staged);
    return;
  }
  if (action !== 'check-archive') assert.match(env.SHA256, /^[0-9a-f]{64}$/);
  if (action === 'publish' || action === 'check-archive') {
    const file = join(env.RUNNER_TEMP, 'zhuyan-tech-cs-manager-' + version + '.tgz');
    const bytes = readFileSync(file);
    if (action === 'publish') assert.equal(sha256(bytes), env.SHA256, 'GitHub archive SHA-256 mismatch');
    const pkg = JSON.parse(execFileSync('tar', ['-xOzf', file, 'package/package.json'], { encoding: 'utf8' }));
    assert.equal(pkg.name, name);
    assert.equal(pkg.version, version);
    assert.equal(pkg.repository.url, 'git+https://github.com/ZhuYanTech/CS-Manager.git');
    assert.equal(pkg.publishConfig?.registry ?? registry, registry);
    const info = await readMetadata();
    const latest = checkVersion(info, version, staged);
    const existing = info.versions[version];
    if (existing) {
      assert.equal(existing.dist.integrity, integrity(bytes), 'Conflicting npm version');
      console.log(name + '@' + version + ' already published with matching integrity');
      return;
    }
    assert.notEqual(latest, version, 'Incomplete npm metadata');
    if (action === 'check-archive') return;
    npm(['publish', file, '--access', 'public', '--ignore-scripts', '--tag', staged ? 'next' : 'latest']);
    return;
  }

  const archive = registry + '/' + name + '/-/cs-manager-' + version + '.tgz';
  if (action === 'verify') {
    const bytes = await waitFor(async () => {
      const info = await get(metadata);
      const latest = checkVersion(info, version, staged);
      const pkg = info.versions[version];
      const visible = latest === version || (staged && info['dist-tags'].next === version);
      if (!pkg || !visible) throw new Error('npm version not visible yet');
      assert.equal(pkg.dist.tarball, archive);
      const data = await get(archive, true);
      assert.equal(sha256(data), env.SHA256, 'Public archive SHA-256 mismatch');
      assert.equal(integrity(data), pkg.dist.integrity, 'npm integrity mismatch');
      return data;
    }, pause);
    smoke(bytes, version);
    console.log('Verified public download, integrity and clean installation of ' + name + '@' + version);
    return;
  }

  assert.equal(action, 'promote');
  assert.ok(staged);
  const info = await readMetadata();
  if (checkVersion(info, version, staged) === version) return;
  assert.equal(info['dist-tags'].next, version, 'Another version holds next');
  npm(['dist-tag', 'add', name + '@' + version, 'latest']);
  await waitFor(async () => {
    if (checkVersion(await get(metadata), version, staged) !== version) throw new Error('Waiting for latest');
  }, pause);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await run(process.argv[2], process.env);
}
