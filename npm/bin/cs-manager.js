#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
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
      encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore']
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
  const destination = path.join(cache, version);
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
  verify(app);
  return app;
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
  delete env.CS_MANAGER_NPM_MANAGED;
  if (global) env.CS_MANAGER_NPM_MANAGED = '1';
  if (args.length === 1 && ['update', 'self-update'].includes(args[0])) {
    if (!global) throw new Error('Updating CS Manager requires a global npm installation.');
    return run(npm[0], [...npm[1], 'install', '--global', `${name}@latest`], env);
  }
  if (target !== 'darwin-arm64') {
    const filename = target === 'linux-x64' ? 'cs-manager-linux-x64' : 'cs-manager-win32-x64.exe';
    const bin = path.join(root, 'assets', filename);
    if (target === 'linux-x64') {
      try { fs.accessSync(bin, fs.constants.X_OK); }
      catch { fs.chmodSync(bin, fs.statSync(bin).mode | 0o111); }
    }
    return run(bin, args, env);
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
