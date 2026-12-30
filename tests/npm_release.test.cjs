const test = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const name = '@zhuyan-tech/cs-manager';
const version = '1.5.10';
const tarball = 'https://registry.npmjs.org/' + name + '/-/cs-manager-' + version + '.tgz';

async function fixture(t) {
  const { run } = await import('../.github/scripts/npm-release.mjs');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'npm-release-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, 'package'));
  fs.writeFileSync(path.join(dir, 'package/package.json'), JSON.stringify({ ...require('../npm/package.json'), version }));
  const file = 'zhuyan-tech-cs-manager-' + version + '.tgz';
  execFileSync('tar', ['-czf', file, 'package'], { cwd: dir });
  const bytes = fs.readFileSync(path.join(dir, file));
  const env = { TAG: 'v' + version, RUNNER_TEMP: dir, SHA256: createHash('sha256').update(bytes).digest('hex') };
  const info = { name, 'dist-tags': { latest: '1.5.9' }, versions: {} };
  const pkg = { dist: { tarball, integrity: 'sha512-' + createHash('sha512').update(bytes).digest('base64') } };
  const writes = [], delays = [], installs = [];
  const deps = {
    get: async url => url === tarball ? bytes : info,
    npm: args => writes.push(args),
    pause: ms => delays.push(ms),
    smoke: (archive, v) => { assert.deepEqual(archive, bytes); installs.push(v); }
  };
  return { run: action => run(action, env, deps), env, info, pkg, writes, delays, installs, deps };
}

test('retry transient registry reads up to three times, never retry ambiguous writes', async t => {
  const { run, deps, delays, info } = await fixture(t);
  let reads = 0;
  deps.get = async () => {
    if (++reads !== 2) throw Error('ECONNRESET');
    return info;
  };
  await run('check');
  assert.equal(reads, 2);
  await assert.rejects(run('publish'), /ECONNRESET/);
  assert.equal(reads, 5);
  assert.deepEqual(delays, [5000, 5000, 10000]);
  deps.get = async () => info;
  let writes = 0;
  deps.npm = () => { writes++; throw Error('publish timed out'); };
  await assert.rejects(run('publish'), /publish timed out/);
  assert.equal(writes, 1);
});

test('publish is versioned, retry-safe and rejects archive and registry conflicts', async t => {
  const { run, env, info, pkg, writes } = await fixture(t);
  await run('check');
  await run('check-archive');
  assert.equal(writes.length, 0);
  await run('publish');
  assert.equal(writes[0][0], 'publish');
  assert.ok(writes[0].includes('--ignore-scripts'));
  assert.deepEqual(writes[0].slice(-2), ['--tag', 'latest']);
  info.versions[version] = pkg;
  await run('publish');
  pkg.dist.integrity = 'bad';
  await assert.rejects(run('check-archive'), /Conflicting/);
  await assert.rejects(run('publish'), /Conflicting/);
  env.SHA256 = '0'.repeat(64);
  await assert.rejects(run('publish'), /SHA-256/);
  env.TAG = 'v1.5.10-beta';
  await assert.rejects(run('check'));
  assert.equal(writes.length, 1);
});

test('retry registry visibility and tarball 404, install once and fail closed on tampering', async t => {
  const { run, env, info, pkg, delays, installs, deps, writes } = await fixture(t);
  const get = deps.get;
  let downloads = 0;
  deps.get = async url => {
    if (url === tarball && ++downloads === 1) throw Error('HTTP 404');
    return get(url);
  };
  deps.pause = async ms => {
    delays.push(ms);
    info.versions[version] = pkg;
    info['dist-tags'].latest = version;
  };
  await run('verify');
  assert.deepEqual(delays, [5000, 10000]);
  assert.deepEqual(installs, [version]);
  env.SHA256 = '0'.repeat(64);
  await assert.rejects(run('verify'), /SHA-256/);
  assert.equal(delays.length, 2);
  assert.equal(installs.length, 1);
  assert.equal(writes.length, 0);
});

test('staged publishing promotes only the expected next and never rolls back latest', async t => {
  const { run, env, info, pkg, installs, writes, deps } = await fixture(t);
  env.TWO_PHASE = 'true';
  info['dist-tags'].next = '1.5.11';
  await assert.rejects(run('publish'), /roll back next/);
  delete info['dist-tags'].next;
  await run('publish');
  assert.deepEqual(writes[0].slice(-2), ['--tag', 'next']);
  info.versions[version] = pkg;
  const tags = info['dist-tags'];
  deps.pause = async () => { tags.next = version; };
  await run('verify');
  assert.deepEqual(installs, [version]);
  delete tags.next;
  await assert.rejects(run('promote'), /holds next/);
  tags.next = version;
  deps.pause = async () => { tags.latest = version; };
  await run('promote');
  await run('promote');
  assert.deepEqual(writes[1], ['dist-tag', 'add', name + '@' + version, 'latest']);
  tags.latest = '1.6.0';
  for (const action of ['check', 'publish', 'verify', 'promote']) {
    await assert.rejects(run(action), /roll back/);
  }
  assert.equal(writes.length, 2);
});
