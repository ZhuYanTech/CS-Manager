const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { createHash } = require('node:crypto');
const { execFileSync, spawnSync } = require('node:child_process');

// Executed as the only gh on PATH for this test. The fake registry persists across retries.
function fakeGitHub() {
  const fs = require('node:fs');
  const { STATE, TAG, FAILURE } = process.env;
  const args = process.argv.slice(2);
  fs.appendFileSync(STATE + '.log', args.join(' ') + '\n');
  const releases = JSON.parse(fs.readFileSync(STATE));
  const release = releases[0];
  if (args[0] === 'api' && args[1] === '--paginate') {
    if (FAILURE === 'network') process.exit(1);
    if (FAILURE === 'delayed' && release && !fs.existsSync(STATE + '.stale')) {
      fs.writeFileSync(STATE + '.stale', '1');
      console.log('[]');
      return;
    }
    console.log(JSON.stringify(releases));
    return;
  }
  if (args[0] === 'release' && args[1] === 'create') {
    if (release || !args.includes('--verify-tag') || !args.includes('--draft')) process.exit(1);
    releases.push({ id: 7, tag_name: TAG, name: args[args.indexOf('--title') + 1], draft: true, assets: [] });
  } else if (args[0] === 'release' && args[1] === 'upload') {
    for (const name of args.slice(5)) {
      if (release.assets.some(a => a.name === name)) process.exit(1);
      const hash = require('node:crypto').createHash('sha256').update(fs.readFileSync(name)).digest('hex');
      release.assets.push({ name, digest: 'sha256:' + hash });
      if (name === 'SHA256SUMS') fs.copyFileSync(name, STATE + '.checksums');
      if (FAILURE === 'partial') break;
    }
  } else if (args[0] === 'api' && args.includes('repos/example/repo/releases/7')) {
    if (args.includes('PATCH') && args.includes('draft=false')) release.draft = false;
    console.log(JSON.stringify(release));
  } else process.exit(1);
  fs.writeFileSync(STATE, JSON.stringify(releases));
}

test('GitHub release resumes a partial upload and rejects conflicting binaries', { skip: process.platform === 'win32' }, t => {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), 'release-'));
  t.after(() => fs.rmSync(cwd, { recursive: true, force: true }));
  const STATE = path.join(cwd, 'state');
  const GITHUB_OUTPUT = path.join(cwd, 'output');
  const name = 'zhuyan-tech-cs-manager-1.2.3.tgz';
  const files = ['CS-Manager-darwin-arm64.zip', 'cs-manager-linux-x64', 'cs-manager-win32-x64.exe'];
  const script = path.resolve(__dirname, '../.github/scripts/github-release.sh');
  const archive = path.join(cwd, name);
  const run = (FAILURE = '') => {
    fs.writeFileSync(STATE + '.log', '');
    fs.writeFileSync(GITHUB_OUTPUT, '');
    const result = spawnSync('bash', [script, archive], { cwd, encoding: 'utf8', env: {
      PATH: cwd + ':' + process.env.PATH, STATE, GITHUB_OUTPUT, FAILURE,
      TAG: 'v1.2.3', GITHUB_REPOSITORY: 'example/repo', GH_TOKEN: 'fake'
    } });
    const output = fs.readFileSync(GITHUB_OUTPUT, 'utf8');
    if (result.status !== 0) assert.equal(output, '');
    return { ...result, output, log: fs.readFileSync(STATE + '.log', 'utf8') };
  };
  fs.writeFileSync(path.join(cwd, 'gh'), '#!/usr/bin/env node\n(' + fakeGitHub + ')();', { mode: 0o755 });
  if (process.platform === 'darwin') {
    fs.writeFileSync(path.join(cwd, 'sha256sum'), '#!/bin/sh\nexec shasum -a 256 "$@"\n', { mode: 0o755 });
  }
  fs.writeFileSync(STATE, '[]');
  fs.mkdirSync(path.join(cwd, 'package/assets'), { recursive: true });
  for (const file of files) fs.writeFileSync(path.join(cwd, 'package/assets', file), file);
  const pack = version => {
    fs.writeFileSync(path.join(cwd, 'package/package.json'), JSON.stringify({ ...require('../npm/package.json'), version }));
    execFileSync('tar', ['-czf', archive, 'package'], { cwd });
  };
  pack('1.2.4');
  const invalid = run();
  assert.notEqual(invalid.status, 0);
  assert.equal(invalid.log, '');
  pack('1.2.3');
  const offline = run('network');
  assert.notEqual(offline.status, 0);
  assert.doesNotMatch(offline.log, /release create/);
  const partial = run('partial');
  assert.notEqual(partial.status, 0);
  assert.match(partial.log, /--generate-notes/);
  assert.doesNotMatch(partial.log, /PATCH/);
  const success = run();
  assert.equal(success.status, 0, success.stderr);
  assert.doesNotMatch(success.log, /release create|darwin-arm64/);
  assert.match(success.log, /PATCH/);
  const digest = createHash('sha256').update(fs.readFileSync(archive)).digest('hex');
  assert.equal(success.output, 'sha256=' + digest + '\n');
  assert.deepEqual(fs.readFileSync(STATE + '.checksums', 'utf8').trim().split('\n').map(line => line.slice(66)), [...files, name]);
  const duplicate = run();
  assert.equal(duplicate.output, success.output);
  assert.doesNotMatch(duplicate.log, /release (create|upload)|PATCH/);
  const state = JSON.parse(fs.readFileSync(STATE));
  state[0].assets.shift();
  state[0].assets[0].digest = 'sha256:wrong';
  fs.writeFileSync(STATE, JSON.stringify(state));
  const conflict = run();
  assert.notEqual(conflict.status, 0);
  assert.doesNotMatch(conflict.log, /release (create|upload)|PATCH/);
  fs.writeFileSync(STATE, '[]');
  const delayed = run('delayed');
  assert.equal(delayed.status, 0, delayed.stderr);
  assert.equal(delayed.output, success.output);
  assert.equal(delayed.log.match(/release create/g).length, 1);
  assert.equal(delayed.log.match(/release upload/g).length, 1);
  assert.equal(delayed.log.match(/api --paginate/g).length, 3);
});
