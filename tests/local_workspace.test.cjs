const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const http = require('node:http');
const {isDeepStrictEqual} = require('node:util');

// The fixture compares synthetic input in memory and returns only routing
// metadata and match flags. Its temporary home contains no user settings.
test('catalog, saved selection, concurrent frame choices, and background Messages requests', async t => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'cs-model-test-'));
  t.after(() => fs.rmSync(home, {recursive: true}));
  const settings = {data_dir: path.join(fs.realpathSync(home), '.claude-science')};
  fs.mkdirSync(settings.data_dir, {mode: 0o700});
  const ids = ['custom/initial', 'claude-custom-test'];
  const messages = [{role: 'user', content: `synthetic request ${path.basename(home)}`}];
  function fieldsFor(route) {
    return route === '/v1/messages' ? {messages, max_tokens: 32, stream: true} : {messages};
  }
  const server = http.createServer(async (req, res) => {
    res.setHeader('Content-Type', 'application/json');
    if (req.method === 'GET' && req.url === '/v1/models?limit=100') {
      res.end(JSON.stringify({data: ids.map(id => ({id}))}));
      return;
    }
    if (req.method === 'POST' && ['/v1/messages', '/v1/messages/count_tokens'].includes(req.url)) {
      let body = '';
      for await (const chunk of req) body += chunk;
      const {model, ...fields} = JSON.parse(body);
      res.end(JSON.stringify({model, route: req.url, bodyMatches: isDeepStrictEqual(fields, fieldsFor(req.url)),
        fixtureHeaderMatches: req.headers['x-fixture-marker'] === 'frame-test'}));
      return;
    }
    res.writeHead(404).end();
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  t.after(() => new Promise(resolve => server.close(resolve)));
  const origin = `http://127.0.0.1:${server.address().port}`;
  Object.assign(process.env, {CS_LOCAL_MODE: '1', CS_LOCAL_HOME: fs.realpathSync(home),
    CS_LOCAL_DEFAULT_MODEL: ids[0], ANTHROPIC_BASE_URL: origin});
  delete process.env.CS_RELEASE_VALIDATION_HOME;
  const modulePath = require.resolve('../resources/csescape-runtime/csescape/local-runtime.cjs');
  let runtime = require(modulePath);
  const catalog = await runtime.models(settings, {}, Error);
  assert.deepEqual(catalog.models.anthropic.map(row => row.id), ids);
  assert.deepEqual(catalog.model_selector.catalog.models.map(row => row.id), ids);
  assert.equal(catalog.default_model_id, ids[0]);
  await assert.rejects(runtime.selection(settings, {model: 'absent'}, Error));
  await runtime.selection(settings, {model: ids[1]}, Error);
  delete require.cache[modulePath];
  runtime = require(modulePath);
  assert.equal(runtime.defaultModel(settings), ids[1]);
  const client = runtime.client(options => options, () => settings);
  async function checkRequest(route, expectedModel, asRequest = false) {
    const body = JSON.stringify({model: 'upstream-default', ...fieldsFor(route)});
    const options = {method: 'POST', body, headers: {'content-type': 'application/json',
      'content-length': String(Buffer.byteLength(body)), 'x-fixture-marker': 'frame-test'}};
    const response = asRequest ? await client.fetch(new Request(origin + route, options)) :
      await client.fetch(origin + route, options);
    assert.equal(response.status, 200);
    assert.deepEqual(await response.json(), {model: expectedModel, route, bodyMatches: true, fixtureHeaderMatches: true});
  }
  await checkRequest('/v1/messages', ids[1]);
  await Promise.all(ids.map(id => runtime.withFrameModel(id, settings, async () => {
    await new Promise(resolve => setImmediate(resolve));
    await checkRequest('/v1/messages/count_tokens', id, true);
    await checkRequest('/v1/messages', id);
  })));
  await checkRequest('/v1/messages', ids[1], true);
  await assert.rejects(client.fetch('http://127.0.0.1:1/v1/messages'), /Unexpected model API origin/);
});
