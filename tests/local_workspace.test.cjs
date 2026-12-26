const {test} = require('node:test');
const assert = require('node:assert/strict');
const {denyCustomRoute} = require('../resources/workspace/release-bootstrap.cjs');
const runtime = require('../resources/workspace/local-runtime.cjs');

// The pinned CLI calls this guard before it can open an inference connection,
// for signed-in and signed-out users alike. Login alone isn't an entitlement
// to forward a workspace prompt to an external provider.
test('custom routes fail closed without constructing a provider client', () => {
  assert.throws(denyCustomRoute, /does not authorize external model backends/);
  assert.deepEqual(Object.keys(runtime), ['nonceScript']);
});
