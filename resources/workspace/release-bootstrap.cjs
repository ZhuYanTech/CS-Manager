'use strict';
const fs = require('node:fs');
const path = require('node:path');
const {execFile} = require('node:child_process');
const runFile = require('node:util').promisify(execFile);
const resources = __dirname;
let managerData, accountHome;
function managerHome(config, env) {
  const root = env.CS_MANAGER_HOME_ROOT;
  const home = config.managerHome;
  if (!root || !path.isAbsolute(root) || home !== path.join(root, 'home')) throw Error('Missing CS Manager home');
  for (const dir of [root, home]) {
    const st = fs.lstatSync(dir);
    if (fs.realpathSync(dir) !== dir || !st.isDirectory() || st.uid !== process.getuid() || (st.mode & 0o077)) {
      throw Error('Invalid CS Manager home');
    }
  }
  const marker = path.join(home, '.cs-manager-escape-home');
  const proof = fs.lstatSync(marker);
  if (!proof.isFile() || proof.uid !== process.getuid() || proof.nlink !== 1 ||
      (proof.mode & 0o077) || fs.readFileSync(marker, 'utf8') !== 'CS Manager isolated Escape data\n') {
    throw Error('Invalid CS Manager home marker');
  }
  return home;
}
function configure() {
  const config = JSON.parse(fs.readFileSync(path.join(resources, 'local-instance.json'), 'utf8'));
  if (config.schema !== 1 || !/^[0-9a-f]{64}$/.test(config.cliSHA256) ||
      typeof config.model !== 'string' || !config.model) throw Error('Invalid workspace configuration');
  const url = new URL(config.baseURL);
  if (url.protocol !== 'http:' || !['127.0.0.1', '[::1]'].includes(url.hostname) ||
      config.baseURL !== url.origin) throw Error('Expected a canonical loopback endpoint');
  const env = process.env;
  const home = managerHome(config, env);
  if (process.platform === 'darwin') {
    const dir = env.CS_MANAGER_ACCOUNT_HOME;
    delete env.CS_MANAGER_ACCOUNT_HOME;
    if (!dir || !path.isAbsolute(dir)) throw Error('Missing macOS account home');
    const canonical = fs.realpathSync(dir);
    if (canonical === '/' || canonical === home || canonical.startsWith(home + '/') ||
        /[\x00-\x1f\x7f-\x9f]/.test(canonical) ||
        !fs.statSync(canonical).isDirectory()) throw Error('Invalid macOS account home');
    accountHome = canonical;
  }
  // Linux and WSL use the exclusive lock held by the session supervisor.
  if (process.platform !== 'linux') holdStartupLease(home);
  delete env.CS_MANAGER_PROVIDER;
  if (config.provider !== undefined) {
    if (url.origin !== 'http://127.0.0.1:1' || !/^[a-f0-9]{64}$/.test(config.provider)) throw Error('Invalid Manager model source');
    env.CS_MANAGER_PROVIDER = config.provider;
  }
  delete env.CS_RELEASE_VALIDATION_HOME;
  env.HOME = home;
  managerData = path.join(home, '.claude-science');
  for (const key of ['ANTHROPIC_API_KEY', 'ANTHROPIC_AUTH_TOKEN', 'ANTHROPIC_CUSTOM_HEADERS',
      'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'http_proxy', 'https_proxy', 'all_proxy']) delete env[key];
  Object.assign(env, {CS_LOCAL_MODE: '1', ANTHROPIC_BASE_URL: url.origin, CS_LOCAL_HOME: home,
    CS_LOCAL_DEFAULT_MODEL: config.model, CS_LOCAL_MODULE: path.join(resources, 'local-runtime.cjs'),
    CS_LOCAL_WEB_DIST: path.join(resources, 'local-web-dist')});
}
// The native helper only requires confinement when the sandbox is available.
// Fail before provider initialization if the wrapper could not be armed.
function validateSandbox(manager) {
  if (!accountHome || manager?.isAvailable() !== true) throw Error('macOS sandbox unavailable');
}
// Seatbelt applies later rules first. Protect the account tree and apply its
// grants before the private tree, so a grant above the workspace cannot open
// the Manager home. Rebasing a private runtime grant onto the account would
// expose unrelated data at the same relative path.
function readHomes(policy) {
  if (!accountHome) throw Error('Missing macOS account home');
  const {homeDenySpellings, homeReadReallows, homeReadLinkFaces} = policy;
  const isPrivate = p => homeDenySpellings.some(dir => p.startsWith(dir + '/'));
  const isAccount = p => p.startsWith(accountHome + '/') && !homeDenySpellings.includes(p) && !isPrivate(p);
  const reads = homeReadReallows.filter(isPrivate);
  const links = homeReadLinkFaces.filter(isPrivate);
  return [
    [accountHome, homeReadReallows.filter(isAccount), homeReadLinkFaces.filter(isAccount)],
    ...homeDenySpellings.map(dir => [dir, reads, links])
  ];
}
// The detached server and its parent each initialize encryption. Only the
// verified Manager home uses the CLI's private file store without a mirror.
function fileKeysOnly(dir) {
  if (!managerData) return false;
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
// Darwin open(2) takes the shared flock atomically. Keep the descriptor until exit.
function holdStartupLease(home) {
  if (process.platform !== 'darwin') throw Error('Expected macOS');
  const {O_RDWR, O_CREAT, O_NOFOLLOW, O_NONBLOCK} = fs.constants;
  const O_SHLOCK = 0x10;
  const fd = fs.openSync(path.join(home, '.claude-science-maintenance.lock'),
    O_RDWR | O_CREAT | O_NOFOLLOW | O_NONBLOCK | O_SHLOCK, 0o600);
  try {
    const st = fs.fstatSync(fd);
    if (!st.isFile() || st.uid !== process.getuid() || (st.mode & 0o077) || st.nlink !== 1) throw Error('Unsafe maintenance lock');
  } catch (err) { fs.closeSync(fd); throw Error('Maintenance lock unavailable', {cause:err}); }
}
function validateServe(settings, skipApprovals, noSandbox, appOrigin) {
  const root = path.join(process.env.CS_LOCAL_HOME, '.claude-science');
  if (settings.data_dir !== root || fs.realpathSync(root) !== root ||
      settings.host !== '127.0.0.1' || settings.require_token !== true ||
      skipApprovals || noSandbox || appOrigin || settings.base_path) {
    throw Error('Expected a protected loopback instance and standard data root');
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
module.exports = {configure, get accountHome() { return accountHome; }, readHomes, validateSandbox,
  fileKeysOnly, requireFreshKeys, beginShutdown, execute, checkDispatch, validateServe, pickFolder};
