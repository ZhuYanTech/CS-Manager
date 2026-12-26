// The Go integration test provides the transformed, relabeled release assets on stdin.
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {test} = require('node:test');
const {runInNewContext} = require('node:vm');

const assets = JSON.parse(readFileSync(0, 'utf8'));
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

test('official sign-in gate is unchanged in local API mode', () => {
  assert.ok(index.includes('(t==null?void 0:t.authenticated)===!1){const i=e.pathname+e.search;'));
  assert.ok(index.includes('if(e.settled)return((t=e.auth)==null?void 0:t.authenticated)===!0&&e.auth.provider==="claude_ai"'));
  assert.ok(!index.includes('authenticated)===!1&&t.api_mode'));
  const signedIn = evaluate(between(index, 'function yat(', 'function dK(') + '\nyat', {});
  assert.equal(signedIn({settled: true, auth: {authenticated: false, api_mode: true}}), false);
  assert.equal(signedIn({settled: true, auth: {authenticated: true, provider: 'api'}}), false);
  assert.equal(signedIn({settled: true, auth: {authenticated: true, provider: 'claude_ai'}}), true);
});

test('the native model selector is not replaced by a Manager catalog', () => {
  const selector = evaluate(between(index, 'const Sy=e=>', 'function s2(') + '\n$Dt', {});
  assert.equal(selector({model_list_source: 'local_api'}), null);
});

test('all pinned artifact downloads use authenticated fetch and Blob URLs', () => {
  assert.equal((index.match(/static canAnchorDownload\(\)\{return!1\}/g) || []).length, 1);
  assert.ok(!index.includes('static canAnchorDownload(){if(hI())'));
  assert.ok(index.includes('async downloadArtifactToFile'));
  assert.ok(index.includes('async downloadVersionToFile'));
});
