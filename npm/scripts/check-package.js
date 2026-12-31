const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { version } = require('../package.json');

const root = path.resolve(__dirname, '../..');
assert.equal(fs.readFileSync(path.join(root, 'VERSION'), 'utf8').trim(), version);
if (process.env.GITHUB_REF_TYPE === 'tag') {
  assert.equal(process.env.GITHUB_REF_NAME, `v${version}`);
}
const archive = path.join(root, 'npm/assets/CS-Manager-darwin-arm64.zip');
const entries = execFileSync('/usr/bin/unzip', ['-Z1', archive], { encoding: 'utf8' });
assert(entries.split('\n').includes('CS Manager.app/Contents/Info.plist'));
for (const [file, format] of [['cs-manager-linux-x64', 'ELF 64-bit LSB'], ['cs-manager-win32-x64.exe', 'PE32+']]) {
  const description = execFileSync('/usr/bin/file', ['-b', path.join(root, 'npm/assets', file)], { encoding: 'utf8' });
  assert(description.includes(format) && description.includes('x86-64'), `Unexpected binary for ${file}: ${description}`);
}

// A plain Windows go build can run native mode without the WSL component.
// The npm release must include the exact helper built by make package.
const relay = fs.readFileSync(path.join(root, 'resources/wsl/manager-relay-linux-amd64'));
const windows = fs.readFileSync(path.join(root, 'npm/assets/cs-manager-win32-x64.exe'));
// PE Optional Header Subsystem must be IMAGE_SUBSYSTEM_WINDOWS_GUI.
assert.equal(windows.readUInt16LE(windows.readUInt32LE(0x3c) + 24 + 68), 2,
  'The Windows GUI must not allocate a console. Run make windows.');
assert(relay.toString('ascii', 0, 4) === '\x7fELF' && windows.includes(relay),
  'The Windows package is missing the current WSL2 helper. Run make package.');
