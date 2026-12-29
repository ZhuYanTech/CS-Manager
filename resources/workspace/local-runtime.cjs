'use strict';
// Loaded only by the pinned candidate's explicit CS_LOCAL_MODE=1 branches.
const fs = require('node:fs');
const path = require('node:path');
const DEFAULT_MODEL = process.env.CS_LOCAL_DEFAULT_MODEL;
const provider = process.env.CS_MANAGER_PROVIDER;
function sourceID() { return provider ? 'manager:' + provider : active(); }

// The bundled engine supports fetch over a Unix socket. The SDK's URL
// never becomes a network endpoint for a Manager-controlled provider.
async function modelFetch(input, options) {
  if (!provider) return fetch(input, options);
  if (!/^[a-f0-9]{64}$/.test(provider) || active() !== 'http://127.0.0.1:1' || typeof Bun === 'undefined') {
    throw Error('Invalid Manager model source');
  }
  const unix = path.join(process.env.CS_LOCAL_HOME, '.model-' + provider.slice(0, 16));
  const stat = fs.lstatSync(unix);
  if (!stat.isSocket() || stat.uid !== process.getuid() || (stat.mode & 0o077)) throw Error('Manager model service unavailable');
  const req = new Request(input, options);
  const url = new URL(req.url);
  if (url.origin !== active() || !['/v1/models', '/v1/messages', '/v1/messages/count_tokens'].includes(url.pathname)) {
    throw Error('Unexpected model request');
  }
  return fetch('http://localhost' + url.pathname + (url.pathname === '/v1/models' || url.search === '?beta=true' ? url.search : ''), {
    unix, method: req.method, redirect: 'error', signal: req.signal,
    headers: {'Content-Type': 'application/json', ...(req.headers.has('anthropic-beta') ? {'anthropic-beta': req.headers.get('anthropic-beta')} : {})},
    body: req.method === 'GET' ? undefined : await req.arrayBuffer()
  });
}
function defaultEffort(settings) { return readState(settings).effort ?? undefined; }
function selector(list, model, effort) {
  return {catalog: {id: 'local-api', models: list.map(row => ({...row, label: row.name, section: 'main',
    thinking: {type: 'effort', effort_options: ['low', 'medium', 'high', 'max'].map(id => ({id, label: id, name: id}))}}))},
    state: {id: 'local-api', model, ...(effort ? {thinking: {type: 'effort', effort}} : {})}};
}
function active() {
  if (process.env.CS_LOCAL_MODE !== '1') throw Error('Local API mode is disabled');
  const url = new URL(process.env.ANTHROPIC_BASE_URL);
  if (process.env.ANTHROPIC_BASE_URL !== url.origin || url.protocol !== 'http:' || !['127.0.0.1', '[::1]'].includes(url.hostname)) {
    throw Error('Candidate requires the verified loopback API');
  }
  return url.origin;
}
function checkedSettings(settings) {
  active();
  const home = fs.realpathSync(process.env.CS_LOCAL_HOME);
  const root = path.join(home, '.claude-science');
  if (fs.realpathSync(settings.data_dir) !== root) throw Error('Instance data directory mismatch');
  return root;
}
function statePath(settings) { return path.join(checkedSettings(settings), 'cs-local-model.json'); }
function readState(settings) {
  const file = statePath(settings);
  try {
    const stat = fs.lstatSync(file);
    if (!stat.isFile() || stat.uid !== process.getuid() || (stat.mode & 0o077) || stat.nlink !== 1 || stat.size > 65536) {
      throw Error('Unsafe local model settings');
    }
    const value = JSON.parse(fs.readFileSync(file, 'utf8'));
    if (!value || Array.isArray(value) || typeof value !== 'object') throw Error('Invalid local model settings');
    return value;
  } catch (error) { if (error.code === 'ENOENT') return {}; throw error; }
}
function selectedModel(state) {
  // A saved workspace selection survives restarts of the same configuration.
  // A different Manager endpoint or initial model starts with its own selection.
  if ((state.configuredModel !== undefined && state.configuredModel !== DEFAULT_MODEL) ||
      (state.configuredOrigin !== undefined && state.configuredOrigin !== sourceID())) return DEFAULT_MODEL;
  return state.model || DEFAULT_MODEL;
}
function defaultModel(settings) { return selectedModel(readState(settings)); }
// Scope explicit chat choices to their own frame, including auxiliary calls
// made during that frame. Background requests use the saved workspace model.
const {AsyncLocalStorage} = require('node:async_hooks');
const frameModel = new AsyncLocalStorage();
function withFrameModel(model, settings, work) {
  return frameModel.run(model || defaultModel(settings), work);
}
function client(factory, settings) {
  return factory({fetch: async (input, init) => {
    const target = new URL(typeof input === 'string' || input instanceof URL ? input : input.url);
    if (target.origin !== active()) throw Error('Unexpected model API origin');
    const messages = target.pathname === '/v1/messages' || target.pathname === '/v1/messages/count_tokens';
    let outgoing = input;
    let options = {...init, redirect: 'error'};
    if (settings && messages) {
      const request = new Request(input, options);
      const body = await request.json();
      const model = frameModel.getStore() || defaultModel(settings());
      if (!model) throw Error('Select a model supplied by the local API');
      body.model = model;
      const headers = new Headers(request.headers);
      headers.delete('content-length');
      outgoing = new Request(request, {body: JSON.stringify(body), headers});
      options = {redirect: 'error'};
    }
    return modelFetch(outgoing, options);
  }, baseURL: active(), apiKey: null, authToken: null, maxRetries: 0,
    defaultHeaders: {'X-Api-Key': null, Authorization: null}});
}
async function catalog() {
  const response = await modelFetch(`${active()}/v1/models?limit=100`, {redirect: 'error', signal: AbortSignal.timeout(10000), headers: {'anthropic-version': '2023-06-01'}});
  if (!response.ok) throw Error(`Local model catalog HTTP ${response.status}`);
  const body = await response.json();
  if (!Array.isArray(body.data)) throw Error('Invalid local model catalog');
  const rows = body.data;
  const ids = new Set();
  for (const row of rows) {
    if (!row || typeof row.id !== 'string' || !/^[!-~]{1,256}$/.test(row.id) || ids.has(row.id)) {
      throw Error('Invalid or duplicate model ID');
    }
    ids.add(row.id);
  }
  if (!ids.size || body.has_more === true) throw Error('Empty or paginated local catalog');
  return rows.map(row => ({id: row.id, name: row.display_name || row.id,
    context_window: row.context_window || row.context_length,
    max_output_tokens: row.max_output_tokens}));
}
async function checkedCatalog(OperationError) {
  try { return await catalog(); }
  catch { throw new OperationError('service_unavailable', 'Local model API unavailable: check the configured API service'); }
}
async function models(settings, input, OperationError) {
  checkedSettings(settings);
  if (input.provider && input.provider !== 'anthropic') throw Error('Unknown provider');
  const list = await checkedCatalog(OperationError);
  const state = readState(settings);
  const model = selectedModel(state);
  return {models: {anthropic: list}, default_model_id: model,
    models_source: 'local_api', model_list_source: 'local_api', selection_source: 'local_api',
    model_selector: selector(list, model, state.effort),
    ...state.effort && {default_effort: state.effort}};
}
async function selection(settings, input, OperationError) {
  const invalid = message => new OperationError('bad_request', message);
  const file = statePath(settings);
  if (input.model === undefined && input.effort === undefined) throw invalid('Provide model and/or effort');
  const list = await checkedCatalog(OperationError);
  if (input.model !== undefined && input.model !== null && !list.some(row => row.id === input.model)) {
    throw invalid('Model is not available from the verified local route');
  }
  if (input.effort !== undefined && input.effort !== null && !['low', 'medium', 'high', 'max'].includes(input.effort)) {
    throw invalid('Invalid reasoning effort');
  }
  const next = {...readState(settings)};
  if (input.model !== undefined) {
    next.model = input.model || DEFAULT_MODEL;
    next.configuredModel = DEFAULT_MODEL;
    next.configuredOrigin = sourceID();
  }
  if (input.effort !== undefined) next.effort = input.effort;
  const temp = `${file}.${process.pid}.tmp`;
  try {
    fs.writeFileSync(temp, JSON.stringify(next) + '\n', {mode: 0o600, flag: 'wx'});
    fs.renameSync(temp, file);
  } finally { try { fs.unlinkSync(temp); } catch (error) { if (error.code !== 'ENOENT') throw error; } }
  const model = selectedModel(next);
  return {default_model_id: model, selection_source: 'local_api',
    model_selector: selector(list, model, next.effort),
    ...next.effort && {default_effort: next.effort}};
}
function status(server, request) {
  active();
  // Retain the daemon's native request identity; never manufacture a user or token.
  server.getUser(request);
  return {authenticated: false, api_mode: true, provider: 'api',
    subscription_type: null, rate_limit_tier: null, restart_pending: false,
    dangerously_skip_approvals: server.ctx.dangerouslySkipApprovals,
    reauth_required: false};
}
// Only the already validated local nonce interstitial embeds this script.
// Keep the native one-use nonce POST and the browser's own cookie/CSRF session.
const NONCE_SCRIPT = '<script>document.addEventListener("DOMContentLoaded",()=>{const u=new URL(location.href),n=u.searchParams.get("nonce"),f=document.querySelectorAll("#op-signin form");if(u.protocol!=="http:"||!["localhost","127.0.0.1","[::1]"].includes(u.hostname)||u.pathname!=="/"||!n||f.length!==1)return;const x=f[0],h=x.querySelectorAll("input[type=hidden][name=nonce]"),d=x.querySelectorAll("input[type=hidden][name=dest]");if(x.method!=="post"||x.action!==new URL("/api/auth/nonce",u).href||h.length!==1||h[0].value!==n||d.length!==1||x.dataset.operonShellSubmitted)return;x.dataset.operonShellSubmitted="1";x.requestSubmit()},{once:true})</script>';
function nonceScript() { active(); return NONCE_SCRIPT; }
module.exports = {client, withFrameModel, models, selection, status, defaultModel, defaultEffort, checkedSettings, nonceScript};
