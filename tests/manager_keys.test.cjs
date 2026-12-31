'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

test('validated macOS homes isolate sandbox grants and private encryption keys', {skip: process.platform !== 'darwin'}, t => {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'manager-keys-')));
  const env = {...process.env};
  t.after(() => {
    for (const name of Object.keys(process.env)) if (!(name in env)) delete process.env[name];
    Object.assign(process.env, env);
    fs.rmSync(root, {recursive: true, force: true});
  });
  const home = path.join(root, 'home');
  const dir = path.join(home, '.claude-science');
  const file = path.join(dir, 'encryption.key');
  const backups = path.join(dir, '.key-backups');
  fs.mkdirSync(dir, {recursive: true, mode: 0o700});
  fs.mkdirSync(backups, {mode: 0o700});
  const loader = path.join(root, 'release-bootstrap.cjs');
  fs.copyFileSync(path.join(__dirname, '../resources/workspace/release-bootstrap.cjs'), loader);
  fs.writeFileSync(path.join(root, 'local-instance.json'), JSON.stringify({
    schema: 1, cliSHA256: 'a'.repeat(64), model: 'test', baseURL: 'http://127.0.0.1:3425', managerHome: home
  }));
  process.env.CS_MANAGER_HOME_ROOT = root;
  process.env.CS_RELEASE_VALIDATION_HOME = home;
  const runtime = require(loader);
  assert.equal(runtime.fileKeysOnly(dir), false);
  assert.throws(() => runtime.configure(), /ENOENT/);
  assert.equal(runtime.fileKeysOnly(dir), false);
  fs.writeFileSync(path.join(home, '.cs-manager-escape-home'), 'CS Manager isolated Escape data\n', {mode: 0o600});
  delete process.env.CS_MANAGER_ACCOUNT_HOME;
  assert.throws(() => runtime.configure(), /Missing macOS account home/);
  for (const invalid of ['/', home, dir]) {
    process.env.CS_MANAGER_ACCOUNT_HOME = invalid;
    assert.throws(() => runtime.configure(), /Invalid macOS account home/);
  }
  process.env.CS_MANAGER_ACCOUNT_HOME = root;
  runtime.configure();
  assert.equal(process.env.CS_MANAGER_ACCOUNT_HOME, undefined);
  assert.equal(process.env.HOME, home);
  assert.equal(runtime.accountHome, root);
  assert.throws(() => runtime.validateSandbox({isAvailable: () => false}), /sandbox unavailable/);
  assert.doesNotThrow(() => runtime.validateSandbox({isAvailable: () => true}));
  const grant = path.join(root, 'shared files');
  const stage = path.join(dir, 'stage');
  assert.deepEqual(runtime.readHomes({
    homeDenySpellings: [home],
    homeReadReallows: [root, home, grant, stage, root + '-other/file'],
    homeReadLinkFaces: [grant, stage]
  }), [[root, [grant], [grant]], [home, [stage], [stage]]]);
  assert.equal(process.env.CS_RELEASE_VALIDATION_HOME, undefined);
  assert.equal(runtime.fileKeysOnly(dir), true);
  assert.throws(() => runtime.fileKeysOnly(home), /Unexpected/);
  assert.doesNotThrow(() => runtime.requireFreshKeys(dir));
  for (const existing of [file, path.join(dir, 'operon-cli.db'), path.join(backups, 'encryption.key.replaced')]) {
    fs.writeFileSync(existing, 'incomplete', {mode: 0o600});
    assert.equal(runtime.fileKeysOnly(dir), true);
    assert.throws(() => runtime.requireFreshKeys(dir), /Restore/);
    assert.equal(fs.readFileSync(existing, 'utf8'), 'incomplete');
    fs.unlinkSync(existing);
  }
  const other = path.join(home, 'other');
  fs.writeFileSync(other, 'fixture', {mode: 0o600});
  fs.symlinkSync(other, file);
  assert.throws(() => runtime.fileKeysOnly(dir), /Unsafe/);
  fs.unlinkSync(file);
  fs.linkSync(other, file);
  assert.throws(() => runtime.fileKeysOnly(dir), /Unsafe/);
  fs.unlinkSync(other);
  fs.chmodSync(file, 0o644);
  assert.throws(() => runtime.fileKeysOnly(dir), /Unsafe/);
  fs.chmodSync(file, 0o600);
  assert.equal(runtime.fileKeysOnly(dir), true);
});
