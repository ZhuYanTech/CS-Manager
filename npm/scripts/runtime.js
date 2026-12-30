// Official Claude Science 0.1.76, build 806773b6. Parts are consecutive,
// unmodified bytes, sized below GitHub's 50 MiB large-file warning.
'use strict';
const assert = require('node:assert/strict');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

const partSize = 48 * 1024 * 1024;
const runtimes = [
  {
    target: 'darwin-arm64',
    file: 'Claude-Science-Desktop-darwin-arm64.zip',
    size: 207663498,
    sha256: 'c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb'
  },
  {
    target: 'linux-x64',
    file: 'operon-linux-x64',
    size: 170195120,
    sha256: 'f13ccc0e22d92983f5fbf558360cd213cd8629694f00565aa09e281d03f058a0'
  }
];

function parts(runtime) {
  return Array.from({ length: Math.ceil(runtime.size / partSize) }, (_, i) => ({
    name: String(i).padStart(2, '0') + '.part',
    size: Math.min(partSize, runtime.size - i * partSize)
  }));
}

function checkDir(dir, entries) {
  assert.ok(fs.lstatSync(dir).isDirectory(), 'Expected directory: ' + dir);
  assert.deepEqual(fs.readdirSync(dir).sort(), entries, 'Unexpected runtime files in ' + dir);
}

function verifyRuntime(root) {
  checkDir(root, runtimes.map(r => r.target));
  for (const runtime of runtimes) {
    const dir = path.join(root, runtime.target);
    const files = parts(runtime);
    checkDir(dir, files.map(p => p.name));
    const hash = createHash('sha256');
    for (const { name, size } of files) {
      const file = path.join(dir, name);
      const stat = fs.lstatSync(file);
      assert.ok(stat.isFile() && stat.size === size, 'Invalid runtime part: ' + file);
      hash.update(fs.readFileSync(file));
    }
    assert.equal(hash.digest('hex'), runtime.sha256, 'Invalid runtime SHA-256: ' + runtime.target);
  }
}

// Generate only into a new tree. A failed or interrupted input validation
// cannot overwrite the existing runtime or expose partially written parts.
function splitRuntime(source, root) {
  assert.ok(source, 'Usage: node npm/scripts/runtime.js <0.1.76-806773b6 directory>');
  assert.ok(!fs.existsSync(root), 'Refusing to replace ' + root);
  const parent = path.dirname(root);
  fs.mkdirSync(parent, { recursive: true });
  const temp = fs.mkdtempSync(path.join(parent, '.runtime-'));
  try {
    const buffer = Buffer.alloc(partSize);
    for (const runtime of runtimes) {
      const file = path.join(source, runtime.file);
      const stat = fs.lstatSync(file);
      assert.ok(stat.isFile() && stat.size === runtime.size, 'Invalid input: ' + file);
      const dir = path.join(temp, runtime.target);
      fs.mkdirSync(dir);
      const fd = fs.openSync(file, 'r');
      try {
        for (const { name, size } of parts(runtime)) {
          let offset = 0;
          while (offset < size) {
            const n = fs.readSync(fd, buffer, offset, size - offset);
            assert.ok(n > 0, 'Unexpected end of ' + file);
            offset += n;
          }
          fs.writeFileSync(path.join(dir, name), buffer.subarray(0, size), { flag: 'wx' });
        }
      } finally {
        fs.closeSync(fd);
      }
    }
    verifyRuntime(temp);
    fs.renameSync(temp, root);
  } finally {
    fs.rmSync(temp, { recursive: true, force: true });
  }
}

const runtimePaths = runtimes.flatMap(r => parts(r).map(p => 'assets/runtime/' + r.target + '/' + p.name));
module.exports = { verifyRuntime, runtimePaths };

if (require.main === module) {
  splitRuntime(process.argv[2], path.resolve(__dirname, '../assets/runtime'));
}
