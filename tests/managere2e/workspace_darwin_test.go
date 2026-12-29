package managere2e

import (
	"encoding/json"
	"fmt"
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

func (m *manager) projects(session daemon) {
	// The page window exists before its initial document is ready. Retry eval
	// only for this read-only readiness check, never after dispatching input.
	m.wait("native nonce exchange and Projects rendering", 40*time.Second, func() bool {
		var ready bool
		err := m.eval(fmt.Sprintf(`
          return ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname) &&
            location.protocol === 'http:' && Number(location.port) === %d &&
            !new URLSearchParams(location.search).has('nonce') &&
            /Projects/.test(document.body?.innerText ?? '') &&
            !!document.querySelector('[data-testid="project-row-link"]')?.getClientRects().length;
        `, session.Port), &ready)
		return err == nil && ready
	})
}

func (m *manager) defaultModel() string {
	var result struct {
		Default string `json:"default_model_id"`
		Models  struct{ Anthropic []struct{ ID string } }
	}
	m.check(m.eval(`return await (await fetch('/api/models', {cache: 'no-store'})).json()`, &result))
	models := result.Models.Anthropic
	m.require(len(models) == 2 && ((models[0].ID == modelA && models[1].ID == modelB) ||
		(models[0].ID == modelB && models[1].ID == modelA)), "WebView did not see both synthetic models")
	m.require(result.Default == modelA || result.Default == modelB, "unknown workspace default")
	return result.Default
}

// Use the original Science model selector on an empty composer. Never
// insert a prompt or trigger inference; the fixture only serves GET /v1/models.
func (m *manager) selectNativeModel() {
	m.require(m.defaultModel() == modelA, "incorrect initial workspace default")
	m.click(`[data-testid="project-row-link"][aria-label="Open project Example project"]`, "")
	m.click(`[data-testid="new-session-button"]`, "")
	for i, suffix := range []string{"A", "B"} {
		label := "Synthetic GUI test " + suffix
		if i == 1 {
			m.waitScript("active composer model menu", activeComposer+`
              const trigger = composer && findVisible('button[data-testid="model-selector"], [data-testid="model-selector"] button', composer);
              if (!trigger || trigger.disabled) return false;
              trigger.click();
              return true;
            `)
			m.click(`[role="menuitemradio"], [role="menuitem"]`, label)
		}
		m.waitScript("active composer model "+suffix, activeComposer+`
          return selection?.textContent.includes(`+jsString(label)+`) === true;
        `)
		m.requireCatalogOnly()
		m.capture(m.page, "native-model-"+suffix)
	}
}

func (m *manager) workspace(report map[string]any) {
	start := time.Now()
	session := m.openApp(210 * time.Second)
	m.projects(session)
	m.t.Logf("first APP launch through status verification and Projects: %v", time.Since(start).Round(time.Millisecond))
	m.capture(m.page, "projects")
	m.requireCatalogOnly()
	m.selectNativeModel()
	folder := m.grantFolder()
	m.verifyFolder(folder)
	before := m.defaultModel()
	m.stop()
	m.requireCatalogOnly()
	start = time.Now()
	restarted := m.openApp(60 * time.Second)
	m.require(restarted.StartedAt != session.StartedAt, "Manager did not start a new daemon generation")
	m.projects(restarted)
	m.t.Logf("APP restart through status verification and Projects: %v", time.Since(start).Round(time.Millisecond))
	m.verifyFolder(folder)
	m.require(m.defaultModel() == before, "workspace default model did not survive restart")
	m.stop()
	m.requireCatalogOnly()
	m.capture(m.main, "manager")
	report["provider_catalog_requests"] = len(m.provider.records())
	report["inference_requests"] = 0
	for _, key := range []string{"projects", "first_launch_catalog_only", "native_model_selection",
		"folder_confirmation", "folder_restart", "stop", "restart", "model_persistence"} {
		report[key] = "passed"
	}
}
