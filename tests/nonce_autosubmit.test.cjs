const {test} = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const runtime = require('../resources/csescape-runtime/csescape/local-runtime.cjs');

function exercise({url = 'http://127.0.0.1:8765/?nonce=synthetic-once', action = 'http://127.0.0.1:8765/api/auth/nonce',
  hidden = 'synthetic-once', forms = 1, method = 'post', dest = 1} = {}) {
  process.env.CS_LOCAL_MODE = '1';
  process.env.ANTHROPIC_BASE_URL = 'http://127.0.0.1:8765';
  const script = runtime.nonceScript().replace(/^<script>/, '').replace(/<\/script>$/, '');
  let submitted = 0;
  const form = {
    method, action, dataset: {},
    querySelectorAll: selector => selector.includes('name=nonce') ? (hidden === null ? [] : [{value: hidden}]) :
      selector.includes('name=dest') ? Array.from({length: dest}, () => ({value: '/'})) : [],
    requestSubmit() { submitted++; },
  };
  let parsed = false, onReady;
  const document = {
    addEventListener: (name, handler, options) => {
      assert.equal(name, 'DOMContentLoaded');
      assert.equal(options.once, true);
      onReady = handler;
    },
    querySelectorAll: selector => parsed && selector === '#op-signin form' ? Array.from({length: forms}, () => form) : [],
  };
  vm.runInNewContext(script, {URL, location: {href: url}, document});
  assert.equal(submitted, 0, 'inline script executes before browser has parsed the form');
  assert.equal(typeof onReady, 'function');
  parsed = true;
  onReady();
  return {submitted, form};
}

test('local nonce form submits once through native POST path', () => {
  const {submitted, form} = exercise();
  assert.equal(submitted, 1);
  assert.equal(form.dataset.operonShellSubmitted, '1');
});

test('bad origin, path, method, action, nonce, destination, and ambiguous forms do not submit', () => {
  for (const values of [
    {url: 'http://example.invalid/?nonce=synthetic-once'},
    {url: 'http://127.0.0.1:8765/projects?nonce=synthetic-once'},
    {url: 'http://127.0.0.1:8765/'},
    {method: 'get'},
    {action: 'http://127.0.0.1:8765/another'},
    {hidden: 'different'}, {hidden: null}, {dest: 0}, {forms: 2},
  ]) assert.equal(exercise(values).submitted, 0, JSON.stringify(values));
});

test('local nonce script is unavailable outside verified local mode', () => {
  process.env.CS_LOCAL_MODE = '0';
  assert.throws(() => runtime.nonceScript(), /Local API mode is disabled/);
});
