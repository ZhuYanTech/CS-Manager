const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {test} = require('node:test');
const {runInNewContext} = require('node:vm');

const source = readFileSync(0, 'utf8');
const nativeUA = 'Mozilla/5.0 CSManagerWorkspace/1';
const browserUA = 'Mozilla/5.0';
const authorizeURL = 'https://claude.ai/example-authorize';
const tokenState = 'fixture-state';
const redirect = '/projects/demo?view=recent';
const search = `?redirect=${encodeURIComponent(redirect)}`;

function between(start, end) {
  const first = source.indexOf(start);
  assert.notEqual(first, -1, `Missing start of pinned section: ${start}`);
  const last = source.indexOf(end, first + start.length);
  assert.notEqual(last, -1, `Missing end of pinned section: ${end}`);
  return source.slice(first, last);
}

const component = [
  between('const Xot=', 'function y5('),
  between('function qot(', 'const ore='),
  between('XSe={type:"password"', 'function JSe(').replace(/^XSe=/, 'const XSe='),
  between('function I0n(', 'const X7e='),
].join('\n') + '\nq0n';

function page({userAgent = nativeUA, hostname = '127.0.0.1', query = search, relativeBaseURL = false} = {}) {
  const hooks = [], requests = [], opened = [];
  const location = {hostname, search: query};
  let cursor, inputFocused = false;
  const element = (componentType, props) => ({componentType, ...props});
  const seen = new Set(['loginPaste', 'exchange']);
  const render = runInNewContext(component, {
    a: {jsx: element, jsxs: element, Fragment: 'Fragment'},
    ...Object.fromEntries('ht Yh VE Gr Zje ZS nke'.split(' ').map(name => [name, name])),
    navigator: {userAgent},
    window: {location, open: (...args) => opened.push(args)},
    URLSearchParams, Error,
    f: {
      useState(initial) {
        const i = cursor++;
        if (i >= hooks.length) hooks.push(initial);
        return [hooks[i], value => { hooks[i] = value; }];
      },
      useRef(initial) {
        const i = cursor++;
        if (i >= hooks.length) hooks.push({current: initial});
        return hooks[i];
      },
      useId: () => 'test-id',
      useLayoutEffect() {}, useEffect() {},
    },
    an: 'Claude Science', Na: () => relativeBaseURL, An() {},
    VW: text => text, Yje: () => false, Wt() {}, Ct: {},
    je: () => ({async call(namespace, action, payload) {
      assert.equal(namespace, 'auth');
      assert.ok(seen.has(action), `Unexpected RPC ${action}`);
      requests.push([action, {...payload}]);
      if (action === 'loginPaste') return {authorize_url: authorizeURL, state: tokenState};
      return {redirect};
    }}),
  }, {timeout: 1000});

  function nodes() {
    cursor = 0;
    const result = [];
    function visit(node) {
      if (Array.isArray(node)) node.forEach(visit);
      else if (node && typeof node === 'object') {
        result.push(node);
        if (node['aria-label'] === 'Authorization code') node.ref.current = {focus() { inputFocused = true; }};
        visit(node.children);
      }
    }
    visit(render());
    return result;
  }

  return {nodes, requests, location, opened, get inputFocused() { return inputFocused; }};
}

const button = (nodes, label) => nodes.find(node => node.componentType === 'ht' && node.children === label);
const primary = nodes => nodes.find(node => node.componentType === 'ht' && node.variant === 'primary');

// The pinned event handlers intentionally discard their async return values.
const settle = () => new Promise(resolve => setImmediate(resolve));

test('the native primary button starts the official paste flow and exchanges the whole code', async () => {
  const app = page();
  const initial = app.nodes();
  assert.deepEqual(app.requests, []);
  const signIn = primary(initial);
  assert.equal(signIn.children, 'Sign in on the web');
  assert.equal(signIn.href, undefined);
  assert.equal(button(initial, 'Paste code instead'), undefined);
  signIn.onClick();
  await settle();
  assert.deepEqual(app.requests, [['loginPaste', {provider: 'claude_ai', redirect, organization_uuid: undefined}]]);

  const form = app.nodes();
  const link = form.find(node => node['data-testid'] === 'login-open-auth');
  assert.equal(link.href, authorizeURL);
  assert.equal(link.target, '_blank');
  link.onClick();
  assert.ok(app.inputFocused);
  assert.equal(button(form, 'Continue').disabled, true);
  const code = 'fixture-code#' + tokenState;
  form.find(node => node['aria-label'] === 'Authorization code').onChange({target: {value: code}});
  const ready = app.nodes();
  assert.equal(button(ready, 'Continue').disabled, false);
  ready.find(node => node.componentType === 'form').onSubmit({preventDefault() {}});
  await settle();
  assert.deepEqual(app.requests.slice(1), [['exchange', {provider: 'claude_ai', code, state: tokenState, redirect}]]);
  assert.equal(app.location.href, redirect);
});

test('browser login, organization reauth and redirect-only hosts retain the upstream link', () => {
  for (const options of [
    {userAgent: browserUA}, {userAgent: browserUA + ' CSManagerWorkspace/10'},
    {userAgent: browserUA + ' other-CSManagerWorkspace/1'},
    {hostname: 'demo.operon.localhost'}, {query: search + '&organization_uuid=demo'},
    {query: search + '&error=retry'},
  ]) {
    const app = page(options);
    const nodes = app.nodes();
    const action = primary(nodes);
    assert.equal(action.children, 'Sign in on the web');
    const link = new URL(action.href, 'http://127.0.0.1');
    assert.equal(link.pathname, '/api/auth/login');
    assert.equal(link.searchParams.get('provider'), 'claude_ai');
    assert.equal(link.searchParams.get('redirect'), redirect);
    assert.equal(link.searchParams.get('organization_uuid'), new URLSearchParams(options.query).get('organization_uuid'));
    assert.equal(!!button(nodes, 'Paste code instead'), options.hostname === undefined);
    assert.deepEqual(app.requests, []);
  }
});

test('native organization denial keeps the handoff actions and notice', () => {
  const app = page({query: search + '&auth_error=access_denied&denial=operon_disabled_by_admin&access_request=self_serve'});
  const nodes = app.nodes();
  assert.ok(nodes.some(node => node.handoff?.state === 'self_serve'));
  assert.ok(button(nodes, 'Sign in again').href.startsWith('/api/auth/login?'));
  button(nodes, 'Open Organization settings').onClick();
  assert.deepEqual(app.opened, [['https://claude.ai/admin-settings/claude-science', '_blank', 'noopener']]);
  assert.equal(button(nodes, 'Paste code instead'), undefined);
  assert.deepEqual(app.requests, []);
});

test('native login preserves the pinned sign-in and startup gates', () => {
  const app = page({relativeBaseURL: true});
  assert.ok(app.nodes().some(node => node.componentType === 'ZS' && node.replace && node.to === '/'));
  assert.deepEqual(app.requests, []);
  assert.ok(page({query: '?starting=1'}).nodes().some(node => node.testId === 'sign-in-starting-card'));
});
