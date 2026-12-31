#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const { createHash } = require('node:crypto');
const os = require('node:os');
const path = require('node:path');
const { execFileSync, spawn, spawnSync } = require('node:child_process');
const { version, name } = require('../package.json');

const root = path.resolve(__dirname, '..');
const archive = path.join(root, 'assets', 'CS-Manager-darwin-arm64.zip');
const appName = 'CS Manager.app';

function npmCommand() {
  if (process.platform !== 'win32') return ['npm', []];
  const dirs = [...(process.env.PATH || '').split(path.delimiter), path.dirname(process.execPath)];
  for (const dir of dirs) {
    if (!path.isAbsolute(dir) || !fs.existsSync(path.join(dir, 'npm.cmd'))) continue;
    const cli = path.join(dir, 'node_modules', 'npm', 'bin', 'npm-cli.js');
    if (fs.existsSync(cli)) return [process.execPath, [cli]];
  }
  return null;
}

function isNpmGlobal(npm) {
  if (!npm) return false;
  const [command, prefix] = npm;
  try {
    const modules = execFileSync(command, [...prefix, 'root', '--global'], {
      windowsHide: true, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore']
    }).trim();
    return path.join(fs.realpathSync(modules), name) === fs.realpathSync(root);
  } catch {
    return false;
  }
}

function privateDirectory(dir) {
  try {
    fs.mkdirSync(dir, { mode: 0o700 });
  } catch (error) {
    if (error.code !== 'EEXIST') throw error;
  }
  const stat = fs.lstatSync(dir);
  if (!stat.isDirectory() || stat.uid !== process.getuid() || (stat.mode & 0o077)) {
    throw new Error(`Expected a private directory owned by this user at ${dir}`);
  }
}

function verify(app) {
  execFileSync('/usr/bin/codesign', ['--verify', '--deep', '--strict', app], { stdio: 'inherit' });
}

function cachedApp() {
  const caches = path.join(os.homedir(), 'Library', 'Caches');
  fs.mkdirSync(caches, { recursive: true });
  const cache = path.join(caches, 'com.cretu.cs-manager.npm');
  privateDirectory(cache);
  // A locally repacked release can have the same version as an older build.
  const digest = createHash('sha256').update(fs.readFileSync(archive)).digest('hex');
  const destination = path.join(cache, `${version}-${digest}`);
  const app = path.join(destination, appName);
  if (!fs.existsSync(destination)) {
    const stage = fs.mkdtempSync(path.join(cache, '.extract-'));
    try {
      execFileSync('/usr/bin/ditto', ['-x', '-k', archive, stage]);
      verify(path.join(stage, appName));
      try {
        fs.renameSync(stage, destination);
      } catch (error) {
        if (!['EEXIST', 'ENOTEMPTY'].includes(error.code)) throw error;
      }
    } finally {
      fs.rmSync(stage, { recursive: true, force: true });
    }
  }
  privateDirectory(destination);
  verify(app);
  return app;
}

// Windows locks a running .exe. Run a verified per-version copy so npm can
// replace its global package while this GUI is still on screen.
function cachedWindows(source) {
  const local = process.env.LOCALAPPDATA;
  if (!local || !path.isAbsolute(local)) throw new Error('无法定位本机应用缓存目录。');
  const cache = path.join(local, 'com.cretu.cs-manager.npm');
  fs.mkdirSync(cache, { recursive: true });
  if (!fs.lstatSync(cache).isDirectory()) throw new Error('管理器缓存目录不可用。');
  const digest = file => createHash('sha256').update(fs.readFileSync(file)).digest('hex');
  const expected = digest(source);
  const destination = path.join(cache, `${version}-${expected}`);
  const file = path.basename(source);
  if (!fs.existsSync(destination)) {
    const stage = fs.mkdtempSync(path.join(cache, '.extract-'));
    try {
      fs.copyFileSync(source, path.join(stage, file));
      try { fs.renameSync(stage, destination); }
      catch (error) { if (!fs.existsSync(destination)) throw error; }
    } finally {
      fs.rmSync(stage, { recursive: true, force: true });
    }
  }
  const bin = path.join(destination, file);
  if (!fs.lstatSync(destination).isDirectory() || !fs.lstatSync(bin).isFile() || digest(bin) !== expected) {
    throw new Error('管理器缓存校验失败。');
  }
  return bin;
}

const registry = '--registry=https://registry.npmjs.org';

function versionParts(v) {
  if (typeof v !== 'string' || !/^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/.test(v)) {
    throw new Error('无法确认 CS Manager 版本，已停止更新。');
  }
  return v.split('.').map(Number);
}

function newer(latest, current) {
  const a = versionParts(latest);
  const b = versionParts(current);
  const part = a.findIndex((value, i) => value !== b[i]);
  return part !== -1 && a[part] > b[part];
}

function readPackageVersion() {
  const pkg = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8'));
  if (pkg.name !== name) throw new Error('无法确认全局包的名称。');
  return pkg.version;
}

function update(npm, env) {
  const [cmd, prefix] = npm;
  const invoke = (args, timeout) => {
    const result = spawnSync(cmd, [...prefix, ...args], { env, timeout, windowsHide: true, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
    if (result.status !== 0) {
      if (/\bE404\b/.test(result.stdout) || /\bE404\b/.test(result.stderr)) {
        throw new Error('npm 尚未提供此包，当前版本可继续使用。');
      }
      throw new Error('npm 更新失败，请检查网络、npm 配置和全局目录写入权限。');
    }
    return result.stdout;
  };
  const output = invoke(['view', `${name}@latest`, 'version', '--json', registry], 20000);
  let latest;
  try { latest = JSON.parse(output); }
  catch { throw new Error('npm 返回了无法识别的版本。'); }
  if (latest === '0.0.0-stage') throw new Error('npm 尚未提供此包，当前版本可继续使用。');
  if (!newer(latest, version) || !newer(latest, readPackageVersion())) {
    console.log('当前已安装同版本或更高版本。');
    return;
  }
  invoke(['install', '--global', '--ignore-scripts', registry, `${name}@${latest}`], 600000);
  if (readPackageVersion() !== latest) throw new Error('无法核对更新后的全局包版本。');
  const probe = spawnSync(process.execPath, [__filename, '--version'], {
    env, timeout: 45000, windowsHide: true, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe']
  });
  if (probe.status !== 0 || probe.stdout.trim() !== latest) {
    throw new Error('新版启动器的运行版本校验失败，请检查 npm 安装。');
  }
  console.log(`已安装 CS Manager ${latest}。请完全退出管理器，再通过 cs-manager 启动新版。`);
}

function main() {
  const target = `${process.platform}-${process.arch}`;
  if (!['darwin-arm64', 'linux-x64', 'win32-x64'].includes(target)) {
    throw new Error(`Unsupported platform ${target}. Use macOS arm64, Linux x64 or Windows x64.`);
  }
  const args = process.argv.slice(2);
  const npm = npmCommand();
  const global = isNpmGlobal(npm);
  const env = { ...process.env };
  // The native installer also accepts a separately provisioned offline archive.
  if (!path.isAbsolute(env.CS_MANAGER_ASSETS || '')) env.CS_MANAGER_ASSETS = path.join(root, 'assets');
  delete env.CS_MANAGER_NPM_MANAGED;
  if (global) env.CS_MANAGER_NPM_MANAGED = '1';
  if (args.length === 1 && ['update', 'self-update'].includes(args[0])) {
    if (!global) throw new Error('Updating CS Manager requires a global npm installation.');
    return update(npm, env);
  }
  if (target !== 'darwin-arm64') {
    const filename = target === 'linux-x64' ? 'cs-manager-linux-x64' : 'cs-manager-win32-x64.exe';
    const bin = path.join(root, 'assets', filename);
    if (target === 'linux-x64') {
      try { fs.accessSync(bin, fs.constants.X_OK); }
      catch { fs.chmodSync(bin, fs.statSync(bin).mode | 0o111); }
    }
    return run(target === 'win32-x64' ? cachedWindows(bin) : bin, args, env);
  }
  const app = cachedApp();
  const executable = execFileSync('/usr/bin/plutil', ['-extract', 'CFBundleExecutable', 'raw', '-o', '-', path.join(app, 'Contents/Info.plist')], { encoding: 'utf8' }).trim();
  const bin = path.join(app, 'Contents/MacOS', executable);
  if (args.length) return run(bin, args, env);
  const gui = spawn(bin, [], { env, detached: true, stdio: 'ignore' });
  gui.once('error', fail);
  gui.unref();
}

function run(command, args, env) {
  const result = spawnSync(command, args, { stdio: 'inherit', env });
  if (result.error) throw result.error;
  if (result.signal) process.kill(process.pid, result.signal);
  else process.exitCode = result.status;
}

function fail(error) {
  console.error(`cs-manager: ${error.message}`);
  process.exitCode = 1;
}

try { main(); } catch (error) { fail(error); }
