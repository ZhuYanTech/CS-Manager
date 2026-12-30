const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const { createHash } = require('node:crypto');
const { execFileSync, spawnSync } = require('node:child_process');

test('draft recovery binds the archive to its digest and tagged launcher', { skip: process.platform === 'win32' }, t => {
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), 'cs-draft-'));
  t.after(() => fs.rmSync(cwd, { recursive: true, force: true }));
  const git = (...args) => execFileSync('git', args, { cwd, encoding: 'utf8' }).trim();
  git('init', '-q');
  fs.mkdirSync(path.join(cwd, 'npm/bin'), { recursive: true });
  for (const file of ['bin/cs-manager.js', 'package.json', 'README.md']) {
    fs.writeFileSync(path.join(cwd, 'npm', file), file);
  }
  git('add', 'npm');
  git('-c', 'user.name=Test', '-c', 'user.email=test@example.org', '-c', 'commit.gpgsign=false', 'commit', '-qm', 'fixture');
  const commit = git('rev-parse', 'HEAD');
  git('-c', 'tag.gpgSign=false', 'tag', 'v1.2.3');
  fs.renameSync(path.join(cwd, 'npm'), path.join(cwd, 'package'));
  fs.writeFileSync(path.join(cwd, 'gh'), `#!/bin/sh
case "$*" in
  "api --paginate repos/example/repo/releases?per_page=100") cat releases.json ;;
  "api -H Accept: application/octet-stream repos/example/repo/releases/assets/42") cat build.tgz ;;
  *) exit 2 ;;
esac
`, { mode: 0o755 });
  const archive = path.join(cwd, 'build.tgz');
  const pack = () => {
    execFileSync('tar', ['-czf', archive, 'package'], { cwd });
    return createHash('sha256').update(fs.readFileSync(archive)).digest('hex');
  };
  const digest = pack();
  const name = 'zhuyan-tech-cs-manager-1.2.3.tgz';
  const draft = (hash, isDraft = true) => {
    const asset = { id: 42, state: 'uploaded', name, digest: 'sha256:' + hash };
    fs.writeFileSync(path.join(cwd, 'releases.json'), JSON.stringify([
      { name: 'v1.2.3', tag_name: 'v1.2.3', draft: isDraft, assets: [asset] }
    ]));
  };
  const run = (hash = digest) => spawnSync('bash', [path.resolve('.github/scripts/recover-draft.sh'), commit], {
    cwd, encoding: 'utf8', env: { ...process.env, PATH: cwd + ':' + process.env.PATH, RUNNER_TEMP: cwd,
      TAG: 'v1.2.3', SHA256: hash, GITHUB_REPOSITORY: 'example/repo' }
  });
  draft(digest);
  const result = run();
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(fs.readFileSync(path.join(cwd, 'recovery', name)), fs.readFileSync(archive));
  assert.notEqual(run('0'.repeat(64)).status, 0);
  draft(digest, false);
  assert.notEqual(run().status, 0);
  draft(digest);
  fs.writeFileSync(path.join(cwd, 'package/bin/cs-manager.js'), 'changed');
  const changed = pack();
  assert.notEqual(run().status, 0);
  draft(changed);
  assert.notEqual(run(changed).status, 0);
});
