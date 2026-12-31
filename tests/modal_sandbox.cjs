
// Appended to the temporary bootstrap by TestManagerModalSandbox only.
module.exports.validateSandbox = async manager => {
  validateSandbox(manager);
  const assert = require('node:assert/strict');
  const {spawnSync} = require('node:child_process');
  const name = 'compute-provider-modal';
  const frame = '__byoc_helper__';
  const data = managerData;
  const stage = path.join(data, 'sbx-bind-src/byoc-stage/probe');
  const runtime = path.join(data, 'runtime/0.1.76-release');
  const python = path.join(data, 'conda/envs', name, 'bin/python');
  const entry = path.join(runtime, 'compute/operon_compute_provider/__main__.py');
  const provider = path.join(runtime, 'skills/remote-compute-modal/provider.py');
  const helper = [python, '-I', '-B', entry, 'oneshot', provider, 'submit', stage, '1'];
  const run = ([cmd, ...args], env, expected) => {
    const result = spawnSync(cmd, args, {env, stdio: ['ignore', 'pipe', 'pipe'], encoding: 'utf8', timeout: 10000});
    assert.equal(result.status, expected, String(result.error || result.stderr || result.signal));
  };
  fs.mkdirSync(stage, {recursive: true});
  fs.mkdirSync(path.join(data, 'workspaces', frame), {recursive: true});
  const home = process.env.HOME;
  const shared = path.join(path.dirname(home), 'shared files');
  fs.mkdirSync(shared);
  fs.writeFileSync(path.join(shared, 'fixture'), 'hello');
  manager.addReadablePath(shared);
  const [wrapped, env] = await manager.wrapByocSubprocessArgs(helper, {NO_PROXY: 'localhost,127.0.0.1'},
    frame, name, stage, null, null, true);
  assert.equal(wrapped[0], '/usr/bin/sandbox-exec');
  assert.equal(env.HOME, undefined);
  // The unmodified helper exits 69 before auth without confinement, 66 at
  // auth EOF under confinement. Neither case receives a token or calls Modal.
  run(helper, env, 69);
  run(wrapped, env, 66);
  const probe = [python, '-I', '-B', '-c', `
import os, sys
try:
    with open(os.path.join(sys.argv[-1], 'fixture'), 'rb'):
        raise AssertionError("helper read a file from an analysis grant")
except PermissionError:
    pass
for target in sys.argv[1:]:
    try:
        os.listdir(target)
    except PermissionError:
        continue
    raise AssertionError("unexpectedly readable: " + target)
`, accountHome, path.dirname(home), home, data, shared];
  run([...wrapped.slice(0, -helper.length), ...probe], env, 0);
  const writeStage = [python, '-I', '-B', '-c',
    'import sys; open(sys.argv[1], "x").close()', path.join(stage, 'reply.json')];
  run([...wrapped.slice(0, -helper.length), ...writeStage], env, 0);
  const [kernel, kernelEnv] = await manager.wrapByocSubprocessArgs(probe, {HOME: home}, frame, name, null, null, 'modal');
  run(kernel, kernelEnv, 0);

  // Normal analysis gets the read-only grant. Cloud helpers never inherit it.
  const checkGrant = ['/bin/sh', '-c', `
    test "$(/bin/cat "$1/fixture")" = hello || exit 1
    ! /bin/ls "$2" >/dev/null || exit 2
    ! /bin/ls "$3" >/dev/null || exit 3
    ! /usr/bin/touch "$1/forbidden" || exit 4
  `, 'probe', shared, accountHome, home];
  const [analysis, analysisEnv] = await manager.wrapSubprocessArgs(checkGrant, {HOME: home}, frame, name);
  run(analysis, analysisEnv, 0);
  console.error('Modal sandbox checks passed');
  process.exit(0);
};
