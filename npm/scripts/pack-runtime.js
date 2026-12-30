'use strict';
// One-time packaging of immutable platform data. Never called by the app build.
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const { verifyRuntime } = require('./runtime');

const variants = [
  ['darwin-arm64', 1, ['00.part', '01.part']],
  ['darwin-arm64', 2, ['02.part', '03.part', '04.part']],
  ['linux-x64', 1, ['00.part', '01.part', '02.part', '03.part']]
];

function pack(root, output) {
  verifyRuntime(root);
  fs.mkdirSync(output, {mode: 0o700});
  for (const [target, volume, files] of variants) {
    const version = '0.1.76-' + target + '.' + volume;
    const cwd = fs.mkdtempSync(path.join(output, '.tmp-'));
    try {
      const pkg = {
        name: '@zhuyan-tech/cs-runtime',
        version,
        description: 'Static runtime data for CS Manager (' + target + ', volume ' + volume + ')',
        license: 'SEE LICENSE IN README.md',
        repository: { type: 'git', url: 'git+https://github.com/ZhuYanTech/CS-Manager.git' },
        publishConfig: { access: 'public' }, files
      };
      fs.writeFileSync(path.join(cwd, 'package.json'), JSON.stringify(pkg, null, 2) + '\n');
      fs.writeFileSync(path.join(cwd, 'README.md'),
        '# CS Manager runtime data\n\nImmutable ' + target + ' volume ' + volume +
        ' for build 806773b6. CS Manager verifies the assembled file before use. No installation scripts.\n\n' +
        '## License\n\nCopyright Anthropic. The original software is redistributed with permission. ' +
        'Use is subject to the original publisher’s applicable terms. This package grants no additional rights.\n');
      for (const file of files) fs.copyFileSync(path.join(root, target, file), path.join(cwd, file));
      const [result] = JSON.parse(execFileSync('npm', ['pack', '--json', '--ignore-scripts', '--offline', '--pack-destination', output], { cwd, encoding: 'utf8' }));
      assert.equal(result.version, version);
      assert.deepEqual(result.files.map(f => f.path).sort(), ['README.md', 'package.json', ...files].sort());
      console.log(result.filename, result.size, result.integrity);
    } finally {
      fs.rmSync(cwd, { recursive: true, force: true });
    }
  }
}

if (require.main === module) {
  assert.equal(process.argv.length, 4, 'Usage: node npm/scripts/pack-runtime.js <runtime> <new output directory>');
  pack(path.resolve(process.argv[2]), path.resolve(process.argv[3]));
}
module.exports = { variants };
