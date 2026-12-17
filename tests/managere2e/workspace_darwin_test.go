package managere2e

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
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

func (m *manager) conversation() {
	m.require(m.defaultModel() == modelA, "incorrect initial workspace default")
	m.click(`[data-testid="project-row-link"][aria-label="Open project Example project"]`, "")
	m.click(`[data-testid="new-session-button"]`, "")
	var sessionPath string
	for i, model := range []string{modelA, modelB} {
		suffix := []string{"A", "B"}[i]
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
		offset := len(m.provider.records())
		message := "Synthetic Manager test " + suffix + " " + rand.Text()
		m.waitScript("workspace composer input", activeComposer+`
          if (!editor) return false;
          editor.focus();
          return document.execCommand('insertText', false, `+jsString(message)+`);
        `)
		m.waitScript("send from active composer "+suffix, activeComposer+`
          const send = composer && findVisible('[data-testid="send-button"]', composer);
          if (!send || send.disabled || !selection?.textContent.includes(`+jsString(label)+`)) return false;
          send.click();
          return true;
        `)
		m.wait("reply and restored composer "+suffix, 70*time.Second, func() bool {
			return m.script(activeComposer + `return document.body.innerText.includes('CS_MANAGER_REPLY_` + suffix + `') && !!editor;`)
		})
		messages := 0
		for _, row := range m.provider.records()[offset:] {
			switch row.route {
			case messageRoute:
				messages++
				m.require(row.model == model, "inference used an unexpected model")
			case countRoute:
				m.require(row.model == model, "token counting used an unexpected model")
			case catalogRoute:
			default:
				m.t.Fatal("unexpected provider request during conversation")
			}
		}
		m.require(messages > 0, "no actual Messages request")
		var path string
		m.check(m.eval(`return location.pathname`, &path))
		if i == 0 {
			sessionPath = path
		} else {
			m.require(sessionPath != "" && path == sessionPath && m.script(`return document.body.innerText.includes('CS_MANAGER_REPLY_A')`),
				"second turn did not stay in the same visible conversation")
		}
		m.capture(m.page, "conversation-"+strings.ToLower(suffix))
	}
}

func (m *manager) workspace(report map[string]any) {
	start := time.Now()
	session := m.openApp(210 * time.Second)
	m.projects(session)
	m.t.Logf("first APP launch through status verification and Projects: %v", time.Since(start).Round(time.Millisecond))
	m.capture(m.page, "projects")
	m.catalogOnlySince(0)
	m.conversation()
	folder := m.grantFolder()
	m.verifyFolder(folder)
	before := m.defaultModel()
	m.stop()
	offset := len(m.provider.records())
	start = time.Now()
	restarted := m.openApp(60 * time.Second)
	m.require(restarted.StartedAt != session.StartedAt, "Manager did not start a new daemon generation")
	m.projects(restarted)
	m.t.Logf("APP restart through status verification and Projects: %v", time.Since(start).Round(time.Millisecond))
	m.verifyFolder(folder)
	m.require(m.defaultModel() == before, "workspace default model did not survive restart")
	m.stop()
	m.catalogOnlySince(offset)
	m.capture(m.main, "manager")
	for _, key := range []string{"projects", "first_launch_catalog_only", "webview_messages", "same_frame_two_model_routing",
		"folder_confirmation", "folder_restart", "stop", "restart", "model_persistence"} {
		report[key] = "passed"
	}
}
