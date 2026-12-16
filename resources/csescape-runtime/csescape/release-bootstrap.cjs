'use strict';
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const crypto = require('node:crypto');
const {execFile, execFileSync} = require('node:child_process');
const runFile = require('node:util').promisify(execFile);
const resources = __dirname;
const cli = path.join(resources, 'bin', 'claude-science');
let managerData;
let smoke = false;
function configure(setupDesktop) {
  const config = JSON.parse(fs.readFileSync(path.join(resources, 'local-instance.json'), 'utf8'));
  if (config.schema !== 1 || !/^[0-9a-f]{64}$/.test(config.cliSHA256) ||
      typeof config.model !== 'string' || !config.model) throw Error('Invalid CS Escape configuration');
  const url = new URL(config.baseURL);
  if (url.protocol !== 'http:' || !['127.0.0.1', '[::1]'].includes(url.hostname) ||
      config.baseURL !== url.origin) throw Error('CS Escape requires a canonical loopback endpoint');
  const env = process.env;
  const systemHome = fs.realpathSync(execFileSync('/usr/bin/python3', ['-I','-c','import os,pwd; print(pwd.getpwuid(os.getuid()).pw_dir)'], {encoding:'utf8',timeout:5000}).trim());
  let home = systemHome;
  delete env.CS_RELEASE_VALIDATION_HOME;
  if (config.smokeHome) {
    const root = path.resolve(resources, '../../..');
    const expected = path.join(root, 'home');
    const st = fs.lstatSync(expected);
    if (config.smokeHome !== expected || fs.realpathSync(expected) !== expected ||
        systemHome === expected || !st.isDirectory() || st.uid !== process.getuid() ||
        (st.mode & 0o077) || fs.readFileSync(path.join(expected, '.cs-escape-smoke'), 'utf8') !== 'fresh\n') {
      throw Error('Invalid CS Escape smoke directory');
    }
    home = expected;
    env.CS_RELEASE_VALIDATION_HOME = home;
    smoke = true;
    setupDesktop?.(home, 'CS Escape Smoke');
  } else if (config.isolatedHome) {
    const expected = config.isolatedHome;
    const marker = path.join(expected, '.cs-escape-isolated-home');
    const stat = fs.lstatSync(expected);
    const proof = fs.lstatSync(marker);
    if (!path.isAbsolute(expected) || fs.realpathSync(expected) !== expected ||
        expected === systemHome || expected === path.join(systemHome, '.claude-science') ||
        !stat.isDirectory() || stat.uid !== process.getuid() || (stat.mode & 0o077) ||
        !proof.isFile() || proof.uid !== process.getuid() || proof.nlink !== 1 ||
        (proof.mode & 0o077) || fs.readFileSync(marker, 'utf8') !== 'CS Escape isolated home\n') {
      throw Error('Invalid CS Escape isolated home');
    }
    home = expected;
    env.HOME = home;
    setupDesktop?.(home, 'CS Escape Isolated');
  } else if (config.managerHome) {
    const managerRoot = path.resolve(env.CS_MANAGER_HOME_ROOT || '');
    const expected = path.join(managerRoot, 'home');
    const rootStat = fs.lstatSync(managerRoot);
    const st = fs.lstatSync(expected);
    const marker = path.join(expected, '.cs-manager-escape-home');
    const markerStat = fs.lstatSync(marker);
    if (!env.CS_MANAGER_HOME_ROOT || config.managerHome !== expected || fs.realpathSync(managerRoot) !== managerRoot ||
        !rootStat.isDirectory() || rootStat.uid !== process.getuid() || (rootStat.mode & 0o077) ||
        fs.realpathSync(expected) !== expected || !st.isDirectory() || st.uid !== process.getuid() || (st.mode & 0o077) ||
        !markerStat.isFile() || markerStat.uid !== process.getuid() || markerStat.nlink !== 1 ||
        (markerStat.mode & 0o077) || fs.readFileSync(marker, 'utf8') !== 'CS Manager isolated Escape data\n') {
      throw Error('Invalid CS Manager Escape data directory');
    }
    home = expected;
    env.HOME = home;
    if (setupDesktop) throw Error('Manager runtime requires its CLI');
    managerData = path.join(home, '.claude-science');
  } else if (fs.realpathSync(os.homedir()) !== systemHome) {
    throw Error('Operating-system home mismatch');
  }
  holdStartupLease(home);
  for (const key of ['ANTHROPIC_API_KEY', 'ANTHROPIC_AUTH_TOKEN', 'ANTHROPIC_CUSTOM_HEADERS',
      'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'http_proxy', 'https_proxy', 'all_proxy']) delete env[key];
  Object.assign(env, {CS_LOCAL_MODE: '1', ANTHROPIC_BASE_URL: url.origin, CS_LOCAL_HOME: home,
    CS_LOCAL_DEFAULT_MODEL: config.model, CS_LOCAL_MODULE: path.join(resources, 'local-runtime.cjs'),
    CS_LOCAL_WEB_DIST: path.join(resources, 'local-web-dist')});
}
// The detached server and its parent each initialize encryption. Only the
// verified Manager home uses the CLI's private file store without a mirror.
function fileKeysOnly(dir) {
  if (!managerData) return smoke;
  if (dir !== managerData || fs.realpathSync(dir) !== dir) throw Error('Unexpected Manager key directory');
  const root = fs.lstatSync(dir);
  const key = fs.lstatSync(path.join(dir, 'encryption.key'), {throwIfNoEntry: false});
  if (!root.isDirectory() || root.uid !== process.getuid() || (root.mode & 0o077) ||
      (key && (!key.isFile() || key.uid !== process.getuid() || key.nlink !== 1 || (key.mode & 0o077)))) {
    throw Error('Unsafe Manager encryption key storage');
  }
  return true;
}
// Called only after the native parser rejected the file. Never rotate keys
// silently when an existing installation needs to be restored from backup.
function requireFreshKeys(dir) {
  if (!managerData) return;
  const backups = path.join(dir, '.key-backups');
  const stat = fs.lstatSync(backups, {throwIfNoEntry: false});
  if (dir !== managerData || fs.lstatSync(path.join(dir, 'encryption.key'), {throwIfNoEntry: false}) ||
      fs.lstatSync(path.join(dir, 'operon-cli.db'), {throwIfNoEntry: false}) ||
      (stat && (!stat.isDirectory() || fs.readdirSync(backups).length))) {
    throw Error('Restore the original Manager encryption.key before starting');
  }
}
// flock belongs to the inherited open file description. Keep the descriptor until exit.
function holdStartupLease(home) {
  const {O_RDWR, O_CREAT, O_NOFOLLOW} = fs.constants;
  const fd = fs.openSync(path.join(home, '.claude-science-maintenance.lock'), O_RDWR | O_CREAT | O_NOFOLLOW, 0o600);
  try {
    const st = fs.fstatSync(fd);
    if (!st.isFile() || st.uid !== process.getuid() || (st.mode & 0o077) || st.nlink !== 1) throw Error('Unsafe maintenance lock');
    execFileSync('/usr/bin/python3', ['-I', '-c', 'import fcntl; fcntl.flock(3, fcntl.LOCK_SH | fcntl.LOCK_NB)'], {stdio:['ignore','ignore','ignore',fd], timeout:5000});
  } catch (err) { fs.closeSync(fd); throw Error('Maintenance lock unavailable', {cause:err}); }
}
function validateServe(settings, skipApprovals, noSandbox, appOrigin) {
  const root = path.join(process.env.CS_LOCAL_HOME, '.claude-science');
  if (settings.data_dir !== root || fs.realpathSync(root) !== root ||
      settings.host !== '127.0.0.1' || settings.require_token !== true ||
      skipApprovals || noSandbox || appOrigin || settings.base_path) {
    throw Error('CS Escape requires the native protected loopback instance and standard data root');
  }
  const model = process.env.CS_LOCAL_DEFAULT_MODEL;
  settings.max_tokens ??= 8192;
  if (settings.lineage_extraction_model === 'claude-sonnet-4-6') settings.lineage_extraction_model = model;
  if (settings.llm.kernel_default_model === 'claude-haiku-5-5') settings.llm.kernel_default_model = model;
  if (settings.llm.kernel_reasoning_model === 'claude-sonnet-5') settings.llm.kernel_reasoning_model = model;
  if (settings.verification.reviewer_model === 'claude-sonnet-5') settings.verification.reviewer_model = null;
  settings.verification.terminal_sniff_model ??= model;
}
// The OS panel is the only component that browses outside existing grants.
// No request data goes into the script. A selection alone changes no permissions.
const chooseFolder = `try
  return POSIX path of (choose folder with prompt "Choose a folder to share with Claude Science")
on error number -128
  return ""
end try`;
let choosing = false;
async function pickFolder(request, reply) {
  reply.header('Cache-Control', 'no-store');
  if (request.headers.origin !== 'http://' + request.headers.host) {
    return reply.code(403).send({detail: 'Open the folder picker from this workspace.'});
  }
  if (!request.body || typeof request.body !== 'object' || Array.isArray(request.body) || Object.keys(request.body).length) {
    return reply.code(400).send({detail: 'The folder picker takes no parameters.'});
  }
  if (choosing) return reply.code(409).send({detail: 'A folder picker is already open.'});
  choosing = true;
  try {
    const {stdout} = await runFile('/usr/bin/osascript', ['-e', chooseFolder],
      {encoding: 'utf8', timeout: 120000, maxBuffer: 16384});
    const selected = stdout.replace(/\n$/, '');
    if (!selected) return {path: null};
    if (!path.isAbsolute(selected) || /[\x00-\x1f]/.test(selected)) throw Error('Invalid selection');
    return {path: selected === '/' ? '/' : selected.replace(/\/$/, '')};
  } catch {
    return reply.code(503).send({detail: 'Could not open the folder picker. Paste the full path instead.'});
  } finally {
    choosing = false;
  }
}
let draining = false;
let executing = 0;
async function execute(work) {
  if (draining) throw Error('Daemon is shutting down');
  executing++;
  try { return await work(); } finally { executing--; }
}
function beginShutdown(registry) {
  if (draining || executing || registry?.count?.() !== 0) return false;
  const roots = registry?.getRootFrameIds?.();
  if (!Array.isArray(roots) || roots.length !== 0) return false;
  draining = true;
  return true;
}
function checkDispatch() { if (draining) throw Error('Daemon is shutting down'); }
function verifyProcess(pid, port, data, startedAt) {
  const root = path.join(process.env.CS_LOCAL_HOME, '.claude-science');
  if (!Number.isSafeInteger(pid) || pid < 2 || !Number.isInteger(port) || port < 1 || port > 65535 || data !== root || fs.realpathSync(data) !== root) throw Error('Instance identity mismatch');
  const record = JSON.parse(fs.readFileSync(path.join(root, 'operon.lock'), 'utf8'));
  if (record.pid !== pid || record.port !== port || typeof startedAt !== 'string' || !startedAt || record.started_at !== startedAt) throw Error('Instance lock changed');
  const expected = JSON.parse(fs.readFileSync(path.join(resources, 'local-instance.json'), 'utf8')).cliSHA256;
  if (crypto.createHash('sha256').update(fs.readFileSync(cli)).digest('hex') !== expected) throw Error('Release CLI digest mismatch');
  const identity = args => execFileSync('/usr/sbin/lsof', ['-nP', '-a', '-p', String(pid), '-Fpfn', ...args], {encoding: 'utf8', timeout: 5000, stdio: ['ignore', 'pipe', 'ignore']});
  const listeners = identity(['-iTCP:' + port, '-sTCP:LISTEN']).split('\n').filter(line => line.startsWith('n'));
  if (!listeners.length || listeners.some(line => !['n127.0.0.1:' + port, 'n[::1]:' + port].includes(line)) || !listeners.includes('n127.0.0.1:' + port)) throw Error('Unexpected listener address');
  if (!identity(['-d', 'txt', '--', cli]).split('\n').includes('ftxt')) throw Error('Daemon executable or listener mismatch');
}
async function stop(record, data, request) {
  if (process.env.CS_STOP_GENERATION && process.env.CS_STOP_GENERATION !== record.started_at) throw Error('Takeover generation changed');
  verifyProcess(record.pid, record.port, data, record.started_at);
  const response = await request('/daemon/status', 'GET');
  if (response.ok !== true) throw Error('Daemon status unavailable');
  const status = await response.json();
  if (status.pid !== record.pid || status.port !== record.port || status.data_dir !== data || !record.started_at || status.started_at !== record.started_at) throw Error('Daemon status mismatch');
  if (status.boot !== 'serving' || status.active_frames !== 0 || status.active_conversations !== 0) throw Error('Finish active sessions before stopping');
  verifyProcess(record.pid, record.port, data, record.started_at);
  if (!(await request('/daemon/shutdown', 'POST')).ok) throw Error('Daemon refused shutdown');
  for (let i = 0; i < 100; i++) {
    try { process.kill(record.pid, 0); } catch (e) { if (e.code === 'ESRCH') return 0; throw e; }
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw Error('Shutdown pending; inspect daemon before replacing the app');
}
function shutdownSession(record,data) {
  const status = execFileSync('/usr/bin/python3',['-I',path.join(resources,'release-session-stop.py'),data,String(record.pid),String(record.port),record.started_at],{encoding:'utf8',timeout:18000}).trim();
  return {ok:/^2\d\d$/.test(status)};
}
module.exports = {shutdownSession, configure, fileKeysOnly, requireFreshKeys, verifyProcess, stop, beginShutdown, execute, checkDispatch, holdStartupLease, validateServe, pickFolder};
