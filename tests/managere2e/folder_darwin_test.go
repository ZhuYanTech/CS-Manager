package managere2e

import (
	"os"
	"path/filepath"
	"time"
)

// The workspace refuses grants under macOS's protected system temp tree.
// Create an empty external project under this worktree, pin its directory
// identities and remove only the individual empty directories we created.
func (m *manager) newFolder() (string, func()) {
	base, err := os.MkdirTemp(m.repo, "csm-folder-")
	m.check(err)
	folder := filepath.Join(base, "外部项目 A")
	var checks []func() bool
	for _, dir := range []string{base, folder, filepath.Join(folder, "data")} {
		if dir != base {
			m.check(os.Mkdir(dir, 0700))
		}
		original, err := os.Lstat(dir)
		m.check(err)
		unchanged := func() bool {
			resolved, err := filepath.EvalSymlinks(dir)
			if err != nil || resolved != dir {
				return false
			}
			current, err := os.Lstat(dir)
			return err == nil && current.IsDir() && current.Mode().Perm() == 0700 && os.SameFile(original, current)
		}
		checks = append(checks, unchanged)
		m.t.Cleanup(func() {
			if !unchanged() || os.Remove(dir) != nil {
				m.t.Error("external project fixture changed or no longer empty, leaving it in place")
			}
		})
	}
	return folder, func() {
		for _, ok := range checks {
			m.require(ok(), "refusing to grant a changed project directory")
		}
	}
}

func (m *manager) browse(path string, status int) {
	m.t.Helper()
	var got struct {
		Status int
		Child  bool
	}
	m.check(m.eval(`
      const result = await fetch('/api/preferences/host-browse?path=' + encodeURIComponent(`+jsString(path)+`), {cache: 'no-store'});
      const body = await result.json();
      return {status: result.status, child: Array.isArray(body) && body.some(row => row.name === 'data')};
    `, &got))
	m.require(got.Status == status && (status != 200 || got.Child), "wrong folder access or missing child directory")
}

func (m *manager) grantFolder() string {
	folder, checkFolder := m.newFolder()
	checkFolder()
	m.browse(folder, 400)
	// Exercise the route and browser credentials without opening a system picker
	// or letting a request choose the directory to authorize.
	m.require(m.script(`
      const csrf = document.cookie.split('; ').find(v => v.startsWith('operon_csrf='))?.split('=')[1];
      const res = await fetch('/api/preferences/choose-folder', {
        method: 'POST', headers: {'Content-Type': 'application/json', 'x-operon-csrf': csrf},
        body: JSON.stringify({path: 'invalid-parameter'})
      });
      return res.status === 400 && (await res.json()).detail === 'The folder picker takes no parameters.';
    `), "folder picker route missing or unexpectedly accepted a parameter")
	m.waitScript("active composer file menu", activeComposer+`
      const add = composer && findVisible('[data-testid="composer-plus-menu"]', composer);
      if (!add || add.disabled) return false;
      add.click();
      return true;
    `)
	m.waitScript("Your files", hitTest+`
      const item = [...document.querySelectorAll('[role="menuitem"],button')]
        .find(el => visible(el) && el.textContent.includes('Your files'));
      if (!item) return false;
      item.click();
      return true;
    `)
	m.click(`button[title="Grant access to a folder"]`, "")
	m.waitScript("folder path field", hitTest+`
      const input = document.getElementById('grant-folder-path');
      if (!input || !visible(input) || input.value || input.disabled) return false;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(input, `+jsString(folder)+`);
      input.dispatchEvent(new Event('input', {bubbles: true}));
      return true;
    `)
	m.browse(folder, 400)
	m.capture(m.page, "folder-confirm")
	checkFolder()
	m.require(m.script(hitTest+`
      const inputs = document.querySelectorAll('#grant-folder-path');
      const input = inputs[0];
      if (inputs.length !== 1 || input.value !== `+jsString(folder)+` || input.title !== input.value || !visible(input)) return false;
      const modal = input.closest('[role="dialog"][aria-label="Grant folder access"]');
      if (!modal || modal.querySelector('[data-testid="grant-write-effect"], [role="alert"]')) return false;
      const modes = modal.querySelectorAll('input[type="radio"][name="grant-mode"]');
      if (modes.length !== 2 || !modes[0].checked || modes[1].checked ||
          modes[0].closest('label')?.textContent.trim() !== 'Read-only') return false;
      const buttons = [...modal.querySelectorAll('button')].filter(el => el.textContent.trim() === 'Grant this folder');
      if (buttons.length !== 1 || !visible(buttons[0]) || buttons[0].disabled) return false;
      buttons[0].click();
      return true;
    `), "refusing to confirm anything except the read-only test folder")
	m.wait("folder permission confirmation", 10*time.Second, func() bool {
		if m.script(`return !!document.querySelector('[aria-label="Grant folder access"] [role="alert"]')`) {
			m.capture(m.page, "folder-error")
			m.t.Fatal("workspace rejected the test folder")
		}
		return m.script(`return !document.getElementById('grant-folder-path')`)
	})
	m.capture(m.page, "folder-shared")
	return folder
}

func (m *manager) verifyFolder(folder string) {
	m.require(m.script(`
      const {grants} = await (await fetch('/api/preferences/host-grants', {cache: 'no-store'})).json();
      const matching = grants.filter(g => g.hostPath === `+jsString(folder)+`);
      return matching.length === 1 && matching[0].mode === 'ro';
    `), "read-only folder was not registered")
	m.browse(folder, 200)
	m.browse(filepath.Dir(folder), 400)
}
