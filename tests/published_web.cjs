// The Go integration test provides the transformed, relabeled release assets on stdin.
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {test} = require('node:test');
const {runInNewContext} = require('node:vm');

const assets = JSON.parse(readFileSync(0, 'utf8'));
const panel = assets['ControlPanelModal-eydnf6zm'];
const project = assets['ProjectSettings-kkg1tokm'];
const index = assets['index-hy9frvzd'];
const ids = ['custom/initial', 'claude-custom-test'];

function between(text, start, end) {
  const first = text.indexOf(start);
  assert.notEqual(first, -1, `Missing start of pinned section: ${start}`);
  const last = text.indexOf(end, first + start.length);
  assert.notEqual(last, -1, `Missing end of pinned section: ${end}`);
  return text.slice(first, last);
}

// The JSX shim retains children, props and callbacks without loading the browser
// or running application components. All inputs and handlers here are synthetic.
const element = (type, props) => ({type, ...props});
const jsx = {jsx: element, jsxs: element, Fragment: 'Fragment'};
function componentNames(names) {
  return Object.fromEntries(names.split(' ').map(name => [name, name]));
}
function evaluate(source, bindings) {
  return runInNewContext(source, bindings, {timeout: 1000});
}

test('structure and alignment viewers accept the bundled scripts and reject changed bytes', async () => {
  const {webcrypto} = require('node:crypto');
  const {brotliDecompressSync} = require('node:zlib');
  const msa = assets[Object.keys(assets).find(name => name.startsWith('MSAPreview-'))];
  const refs = [...(index + '\n' + msa).matchAll(/"(vendor\/[^"]+\.js)",\w+="(sha384-[A-Za-z0-9+/=]+)"/g)];
  assert.deepEqual(refs.map(m => m[1]).sort(), [
    'vendor/3Dmol-2.5.4.min.js', 'vendor/nightingale-msa-5.6.0.js', 'vendor/structureHost-2.js',
  ]);
  // Exercise Science's actual verifier offline, including its original pins.
  const baseURI = 'https://offline.invalid/';
  let responseBytes;
  const verify = evaluate(between(index, 'async function Wpe(', 'const i_n=') + '\nWpe', {
    kcn: 30000, crypto: webcrypto, btoa, TextDecoder, AbortSignal, URL, document: {baseURI},
    fetch: async url => {
      assert.equal(url, baseURI + responseBytes.name);
      return new Response(responseBytes.body, {headers: {'Content-Type': 'text/javascript'}});
    },
  });
  for (const [, name, digest] of refs) {
    const script = assets[name];
    const unpacked = brotliDecompressSync(Buffer.from(assets[name + '.br'], 'base64'));
    assert.deepEqual(unpacked, Buffer.from(script));
    responseBytes = {name, body: unpacked};
    assert.equal(await verify(name, digest), script);
    responseBytes = {name, body: script + ' '};
    await assert.rejects(verify(name, digest), /integrity check failed/);
  }
});

test('folder picker waits for explicit confirmation and never browses an ungranted path', async () => {
  const state = [], requests = [], grants = [];
  let cursor, result = {path: '/Volumes/Data/实验 A'}, closed = false;
  const dialog = evaluate(between(index, 'function Jtn(', 'function enn(') + '\nJtn', {
    a: jsx, ...componentNames('ht Wa kO sX'), Vi: node => node, mT() {}, Eh() {},
    f: {useState(initial) {
      const i = cursor++;
      if (i >= state.length) state.push(initial);
      return [state[i], value => { state[i] = value; }];
    }},
    Qtn: () => ({data: '/isolated/home'}),
    jLe: () => ({grantPath: {reset() {}, mutate(args, callbacks) {
      grants.push({...args}); callbacks.onSuccess();
    }}}),
    Ot: async path => { requests.push(path); if (result instanceof Error) throw result; return result; },
  });
  function render() {
    cursor = 0;
    const nodes = [];
    function visit(node) {
      if (Array.isArray(node)) node.forEach(visit);
      else if (node && typeof node === 'object') { nodes.push(node); visit(node.children); }
    }
    visit(dialog({onClose: () => { closed = true; }}));
    const button = text => nodes.find(node => node.children === text);
    return {input: nodes.find(node => node.id === 'grant-folder-path'), choose: button('Choose folder…'),
      grant: button('Grant this folder'), modes: nodes.filter(node => node.name === 'grant-mode'),
      alert: nodes.find(node => node.role === 'alert')};
  }
  const edit = value => render().input.onChange({target: {value}});
  for (const path of ['', 'relative', '/', '/isolated/home/', '/foo/../', '/foo/./bar']) {
    edit(path);
    assert.equal(render().grant.disabled, true);
    render().grant.onClick();
  }
  assert.deepEqual(requests, []);
  const pending = render().choose.onClick();
  assert.ok(render().grant.disabled && render().input.disabled && render().choose.disabled);
  await pending;
  assert.deepEqual(requests, ['/preferences/choose-folder']);
  assert.equal(render().input.value, result.path);
  assert.ok(render().modes[0].checked);
  result = {path: null};
  await render().choose.onClick();
  assert.equal(render().input.value, '/Volumes/Data/实验 A');
  result = new Error('picker unavailable');
  await render().choose.onClick();
  assert.equal(render().alert.children, result.message);
  render().modes[1].onChange();
  edit('/Volumes/Other project/');
  assert.equal(render().alert, undefined);
  assert.ok(render().modes[0].checked, 'changing folders must not carry over write access');
  render().modes[1].onChange();
  assert.deepEqual(grants, []);
  assert.equal(closed, false);
  render().grant.onClick();
  assert.deepEqual(grants, [{path: '/Volumes/Other project', mode: 'rw'}]);
  assert.equal(closed, true);
});

test('settings account section hides account controls even when account data is present', () => {
  const start = 'An=e.jsxs("div",{className:"p-4",children:[';
  const expression = between(panel, start, ',e.jsxs(me,{title:"Model"').slice(start.length);
  const display = apiMode => evaluate(`(${expression})`, {
    ...componentNames('me W O Ts Ya Va Sr _e'), e: jsx, D: {api_mode: apiMode},
    Bt: true, Ke: 'fixture account', He: 'fixture', lt: false, ct: true, vn: '#billing',
    Se: 'fixture-org', bn: null, it: false, jn: false, Nn: false, zt: true, ut: true,
    De: 'fixture', Ge: {locked: false},
  });
  const local = display(true);
  assert.equal(local.title, 'Local API');
  assert.equal(local.children.label, 'Model source');
  assert.equal(local.children.description, 'Models are supplied by your local API.');
  const account = display(false);
  assert.equal(account.title, 'Account');
  for (const label of ['fixture account', 'Manage billing', 'Organization', 'Sign out', 'settings-open-local-work']) {
    assert.ok(JSON.stringify(account).includes(label), `Missing positive control: ${label}`);
    assert.ok(!JSON.stringify(local).includes(label), `Unexpected local control: ${label}`);
  }
});

test('actual selector accepts the local catalog and settings dispatches either selected model', () => {
  const selector = evaluate(between(index, 'const Sy=e=>', 'function s2(') + '\n$Dt', {});
  const models = ids.map(id => ({id}));
  const feed = {model_list_source: 'local_api', default_model_id: ids[0],
    model_selector: {catalog: {id: 'fixture', models}, state: {model: ids[0]}}};
  assert.equal(selector({...feed, model_list_source: 'unknown'}), null);
  const row = between(panel, 'e.jsx(W,{label:"Default model"', ',!S&&e.jsx(W,{label:"Reasoning effort"');
  const changes = [];
  for (const id of ids) {
    const view = selector(feed, id);
    assert.equal(view.state.model, id);
    assert.deepEqual(view.catalog.models.map(model => model.id), ids);
    const bindings = {...componentNames('W X ve Za'), e: jsx, a: models, k: view, S: true, r: id,
      b: false, h: null, j: null, y: null, se: null, T: false, l: false, i: chosen => changes.push(chosen),
      ot: {text: 'synthetic reauthentication', signIn: true}};
    const local = evaluate(row, {...bindings, D: {api_mode: true}});
    assert.equal(local.description, 'Set as your default for new sessions.');
    assert.equal(local.control.disabled, false);
    assert.equal(local.control.model, id);
    assert.deepEqual(local.control.models.map(model => model.id), ids);
    local.control.onModel(id);
    const ordinary = evaluate(row, {...bindings, D: {api_mode: false}});
    assert.ok(JSON.stringify(ordinary.description).includes('Sign in again'));
  }
  assert.deepEqual(changes, ids);
});

test('API mode protects both model ID forms from an upstream reset', () => {
  const hook = between(index, 'function n6t(', 'let EA=');
  for (const id of ids) {
    const changes = [];
    const dependencies = [];
    const props = {allModels: ids.map(id => ({id})), selectedModel: id, subagentModel: id,
      onSelectModel: next => changes.push(['main', next]), onSelectSubagentModel: next => changes.push(['subagent', next])};
    let apiMode = true;
    const effect = evaluate(hook + '\nn6t', {Vw: () => [], Wi: () => ({api_mode: apiMode}),
      f: {useEffect: (run, deps) => { dependencies.push(deps); run(); }},
      xIe: () => () => true, pC: new Set([id]), Eu: () => {}, yIe: () => '', JN: () => id});
    effect(props);
    assert.deepEqual(changes, []);
    apiMode = false;
    effect(props);
    assert.deepEqual(changes, [['main', null], ['subagent', null]]);
    assert.ok(dependencies[0].some((value, i) => value === true && dependencies[1][i] === false),
      'Changing API mode must invalidate the effect');
  }
});

test('project menu opens local settings and keeps the ordinary sign-in branch', () => {
  let apiMode = true;
  const menu = evaluate(between(project, 'function Vs(', 'function bs(') + '\nVs', {
    ...componentNames('W Be'), n: jsx, B: componentNames('Root Trigger Popup Header Item'),
    ft: () => ({api_mode: apiMode, authenticated: false}), Qe: () => ({}), fs: () => {},
    l: {useState: initial => [initial, () => {}]}, mt: () => ({}),
  });
  let opened = 0;
  const props = {compact: true, onOpenSettings: () => { opened++; }};
  const [trigger, popup] = menu(props).children;
  assert.equal(trigger.render['aria-label'], 'Local API settings');
  assert.equal(popup.children[0].children, 'Local API');
  assert.equal(popup.children[1].children, 'Settings');
  popup.children[1].onClick();
  assert.equal(opened, 1);
  assert.ok(!JSON.stringify(popup).includes('Sign in'));
  apiMode = false;
  assert.ok(JSON.stringify(menu(props)).includes('Sign in with Claude'));
});

test('published connector asset contains the local-mode markers used by native smoke', () => {
  const connector = assets['CapabilitiesPage-ihqyxm3v'];
  for (const marker of ['servingStale', 'Showing cached Claude directory connectors', 'local-connector-directory-note']) {
    assert.ok(connector.includes(marker), `Missing connector marker: ${marker}`);
  }
});

test('all pinned artifact downloads use authenticated fetch and Blob URLs', () => {
  assert.equal((index.match(/static canAnchorDownload\(\)\{return!1\}/g) || []).length, 1);
  assert.ok(!index.includes('static canAnchorDownload(){if(hI())'));
  assert.ok(index.includes('async downloadArtifactToFile'));
  assert.ok(index.includes('async downloadVersionToFile'));
});

require('./download_paths.cjs')(index, {between, evaluate, jsx});
