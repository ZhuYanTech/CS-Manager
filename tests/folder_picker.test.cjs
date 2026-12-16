const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {runInNewContext} = require('node:vm');

test('native picker only returns a selection and serializes concurrent dialogs', async () => {
  const file = require.resolve('../resources/csescape-runtime/csescape/release-bootstrap.cjs');
  const module = {exports: {}};
  let finish, command;
  const run = (bin, args, options) => {
    command = {bin, args, options};
    return new Promise((resolve, reject) => {
      finish = stdout => stdout instanceof Error ? reject(stdout) : resolve({stdout});
    });
  };
  runInNewContext(readFileSync(file, 'utf8'), {module, __dirname, require: name =>
    name === 'node:util' ? {promisify: () => run} : require(name)});
  const pick = (body = {}, origin = 'http://localhost:8765') => module.exports.pickFolder({
    headers: {host: 'localhost:8765', origin}, body,
  }, {
    header(name, value) { assert.deepEqual([name, value], ['Cache-Control', 'no-store']); },
    code(status) { return {send: response => ({status, ...response})}; },
  });
  assert.equal((await pick({path: 'untrusted-input'})).status, 400);
  assert.equal((await pick({}, 'http://other.invalid')).status, 403);
  assert.equal(command, undefined);
  const first = pick();
  assert.equal((await pick()).status, 409);
  assert.equal(command.bin, '/usr/bin/osascript');
  assert.equal(command.args.length, 2);
  assert.equal(command.args[0], '-e');
  assert.match(command.args[1], /choose folder/);
  assert.match(command.args[1], /on error number -128/);
  assert.doesNotMatch(command.args[1], /untrusted-input/);
  assert.ok(!command.options.shell && command.options.timeout > 0);
  finish('/Volumes/Disk/实验 A/\n');
  assert.deepEqual({...await first}, {path: '/Volumes/Disk/实验 A'});
  for (const output of ['\n', '', '/', 'relative', '/folder\nname/\n', new Error('sensitive details')]) {
    const next = pick();
    finish(output);
    const response = await next;
    if (output === '/') assert.equal(response.path, '/');
    else if (typeof output === 'string' && !output.trim()) assert.equal(response.path, null);
    else {
      assert.equal(response.status, 503);
      assert.doesNotMatch(response.detail, /sensitive details/);
    }
  }
});
