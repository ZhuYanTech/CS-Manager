const assert = require('node:assert/strict');
const {test} = require('node:test');

module.exports = function testDownloadPaths(index, {between, evaluate, jsx}) {
  function harness() {
    const requests = [], downloads = [], notices = [], authChecks = [];
    const document = {
      createElement(tag) {
        assert.equal(tag, 'a');
        return {click() { downloads.push({href: this.href, filename: this.download}); }};
      },
      body: {appendChild() {}, removeChild() {}},
    };
    const payload = new Blob(['workspace file']);
    const blobURL = 'blob:https://workspace.test/download';
    const revoked = [];
    let status = 200, fail = false;
    const bindings = {
      document, URLSearchParams,
      URL: {
        createObjectURL(blob) { assert.equal(blob, payload); return blobURL; },
        revokeObjectURL(url) { revoked.push(url); },
      },
      He: encodeURIComponent, ls: path => '/api' + path, nK: name => name.split('/').pop(),
      ns: () => ({Authorization: 'Bearer test-session'}),
      ri: ({status}) => { authChecks.push(status); },
      EI: () => 'test-csrf', Yit: new Set(['POST']),
      async fetch(path, options) {
        requests.push({path, ...options, headers: {...options.headers}});
        if (fail) throw new TypeError('Download request rejected');
        return {
          ok: status === 200, status, statusText: 'Not found',
          headers: new Headers({'Content-Disposition': 'attachment; filename="server.zip"'}),
          async blob() { assert.equal(status, 200); return payload; },
          async json() { return {detail: 'File is unavailable'}; },
        };
      },
      a: jsx, Vi: node => node, Go: () => ({doc: {}, win: {}}), Qke: 'file-icon', rt: name => name,
      c6e: () => ({broken: false}), f: {useRef: () => ({}), useEffect() {}},
      Utt: encodeURIComponent, Hsn: () => 'png',
      Eu: message => { notices.push(message); },
    };
    const source = [
      between(index, 'function dx(', 'class rK '),
      between(index, 'async function El(', 'const Qit='),
      between(index, 'function vb(', 'function ak('),
      between(index, 'async function mre(', 'async function Mit('),
      'class Zl {' + between(index, 'async downloadSkill(', 'async getModels(') +
        between(index, 'static canAnchorDownload(', 'async uploadProjectAttachment(') + '}',
      between(index, 'function pZ(', 'function c6e('),
      between(index, 'function Vsn(', 'function Wsn('),
      '({api: new Zl(), lightbox: Vsn})',
    ].join('\n');
    return {
      ...evaluate(source, bindings), requests, downloads, notices, authChecks, blobURL, revoked,
      rejectFetch() { fail = true; },
      setStatus(value) { status = value; },
    };
  }

  function checkPrivateRequest(request, path, options = {}) {
    assert.deepEqual(request, {
      path, mode: 'same-origin', redirect: 'error', credentials: 'include',
      headers: {Authorization: 'Bearer test-session'}, ...options,
    });
  }

  test('published artifact, version, and bundle downloads authenticate and hand off a Blob', async t => {
    const cases = [
      ['artifact save-as', api => api.downloadArtifactToFile('artifact', {saveAs: 'folder/report.csv'}),
        '/api/artifacts/artifact', 'report.csv'],
      ['version with metadata', api => api.downloadVersionToFile('version', {includeMetadata: true, saveAs: 'ignored'}),
        '/api/artifacts/versions/version?include_metadata=true', 'server.zip'],
      ['session bundle', api => api.downloadSessionBundle('frame', {scope: 'session', versionId: 'version'}),
        '/api/frames/frame/bundle?scope=session&versionId=version', 'server.zip'],
      ['script bundle', api => api.downloadScriptBundle('artifact'), '/api/artifacts/artifact/script-bundle', 'server.zip'],
      ['skill bundle', api => api.downloadSkill('skill'), '/api/skills/catalog/skill/download', 'server.zip'],
      ['selected artifacts', api => api.downloadSelectedArtifacts(['first', 'second'], true),
        '/api/artifacts/download?include_metadata=true', 'server.zip', {
          method: 'POST', body: '["first","second"]',
          headers: {'Content-Type': 'application/json', Authorization: 'Bearer test-session', 'x-operon-csrf': 'test-csrf'},
        }],
    ];
    for (const [name, download, path, filename, options] of cases) {
      await t.test(name, async () => {
        const state = harness();
        await download(state.api);
        assert.equal(state.requests.length, 1);
        checkPrivateRequest(state.requests[0], path, options);
        assert.deepEqual(state.authChecks, [200]);
        assert.deepEqual(state.downloads, [{href: state.blobURL, filename}]);
        assert.deepEqual(state.revoked, [state.blobURL]);

        state.rejectFetch();
        await assert.rejects(download(state.api), /Download request rejected/);
        assert.equal(state.downloads.length, 1);
      });
    }
  });

  test('cell image lightbox saves local files through authenticated fetch and reports failures', async () => {
    const state = harness();
    const render = image => state.lightbox({images: [image], frameId: 'frame', index: 0, onClose() {}, onNav() {}});
    const findAction = (node, label) => {
      if (node?.children === label) return node;
      const children = Array.isArray(node?.children) ? node.children : [node?.children];
      return node && children.map(child => findAction(child, label)).find(Boolean);
    };
    const action = findAction(render({path: '/workspace/plot.png', filename: 'plot.png'}), 'Save file');
    assert.equal(action.type, 'button');
    assert.equal(action.href, undefined);
    await action.onClick({stopPropagation() {}});
    assert.deepEqual(state.authChecks, [200]);
    checkPrivateRequest(state.requests[0], '/api/compute/local/download?path=%2Fworkspace%2Fplot.png&disposition=inline&confine=workspaces');
    assert.deepEqual(state.downloads, [{href: state.blobURL, filename: 'plot.png'}]);

    state.setStatus(404);
    await action.onClick({stopPropagation() {}});
    assert.match(state.notices[0], /HTTP 404.*try again/);
    state.rejectFetch();
    await action.onClick({stopPropagation() {}});
    assert.match(state.notices[1], /workspace is running.*try again/);
    assert.equal(state.downloads.length, 1);

    const open = findAction(render({sha256: 'image', content_type: 'image/png', filename: 'plot.png'}), 'Open file ↗');
    assert.equal(open.type, 'a');
    assert.equal(open.href, '/api/frames/frame/cell-images/image.png');
    assert.equal(open.target, '_blank');
    assert.equal(open.rel, 'noreferrer');
  });
};
