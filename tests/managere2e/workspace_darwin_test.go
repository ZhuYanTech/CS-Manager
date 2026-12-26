package managere2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

const hitTest = `
  const visible = element => {
    const r = element.getBoundingClientRect();
    const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return r.width > 0 && r.height > 0 && !!hit && element.contains(hit);
  };
  const findVisible = (selector, root = document) => [...root.querySelectorAll(selector)].find(visible);
`

const activeComposer = hitTest + `
  const editor = findVisible('[data-testid="composer"] [contenteditable="true"]');
  const composer = editor?.closest('[data-testid="composer"]');
  const selection = composer?.querySelector('[data-testid="model-selector"]');
`

func jsString(value string) string {
	quoted, _ := json.Marshal(value)
	return string(quoted)
}

func (m *manager) click(selector, label string) {
	m.t.Helper()
	m.waitScript(selector+" "+label, hitTest+fmt.Sprintf(`
      const button = [...document.querySelectorAll(%s)].find(el =>
        visible(el) && !el.disabled && el.getAttribute('aria-disabled') !== 'true' &&
        el.textContent.trim().startsWith(%s));
      if (!button) return false;
      button.click();
      return true;
    `, jsString(selector), jsString(label)))
}

// Wait for the official account screen after the one-time local link has been
// consumed. The nonce interstitial itself also has a sign-in control.
func (m *manager) signedOut(session daemon) {
	m.t.Helper()
	m.wait("official account sign-in", 40*time.Second, func() bool {
		var ready bool
		err := m.eval(hitTest+fmt.Sprintf(`
          if (location.protocol !== 'http:' || !['localhost', '127.0.0.1', '[::1]'].includes(location.hostname) ||
              Number(location.port) !== %d || location.pathname !== '/login' ||
              new URLSearchParams(location.search).has('nonce')) return false;
          const signIn = [...document.querySelectorAll('button,a')].some(el =>
            visible(el) && el.innerText.trim() === 'Sign in on the web');
          return signIn && !findVisible('[data-testid="project-row-link"], [data-testid="composer"]');
        `, session.Port), &ready)
		return err == nil && ready
	})
}

// Use the same local session and CSRF header as the product's model settings.
func (m *manager) checkSignedOutModels() {
	m.t.Helper()
	var results []struct {
		Code   int
		Denied bool
	}
	m.check(m.eval(`
      const csrf = document.cookie.split('; ').find(c => c.startsWith('operon_csrf='))?.slice('operon_csrf='.length);
      if (!csrf) return [];
      const catalog = await fetch('/api/models', {cache: 'no-store'});
      const selection = await fetch('/api/models/selection', {method: 'PUT',
        headers: {'Content-Type': 'application/json', 'X-Operon-Csrf': csrf},
        body: JSON.stringify({model: `+jsString(modelB)+`, effort: 'low'})});
      return Promise.all([catalog, selection].map(async r => ({code: r.status,
        denied: (await r.json()).detail === 'Internal server error'})));
    `, &results))
	m.require(len(results) == 2, "missing local browser session")
	for i, result := range results {
		if result.Code != 500 || !result.Denied {
			m.t.Fatalf("signed-out %s returned HTTP %d", []string{"model catalog", "model selection"}[i], result.Code)
		}
	}
}

func (m *manager) workspace(report map[string]any) {
	// The launcher fetches the catalog on request, then verifies the chosen
	// model while building the workspace. A reused build needs neither request.
	catalog := requestRecord{catalogRoute, "anonymous", ""}
	want := []requestRecord{catalog, catalog}
	session := m.openApp(210 * time.Second)
	m.signedOut(session)
	m.checkSignedOutModels()
	m.capture(m.page, "official-sign-in")
	m.stop()
	m.require(slices.Equal(m.provider.records(), want), "unexpected provider traffic during first signed-out launch")

	restarted := m.openApp(60 * time.Second)
	m.require(restarted.StartedAt != session.StartedAt, "Manager did not start a new daemon generation")
	m.signedOut(restarted)
	m.checkSignedOutModels()
	m.stop()
	m.require(slices.Equal(m.provider.records(), want), "signed-out restart contacted the provider")
	m.capture(m.main, "manager")
	report["official_sign_in"] = "passed"
	report["signed_out_restart"] = "passed"
	report["provider_catalog_requests_during_setup"] = len(want)
	report["signed_out_workspace_provider_requests"] = 0
	report["stop"] = "passed"

}
