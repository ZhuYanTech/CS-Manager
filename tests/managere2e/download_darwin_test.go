package managere2e

import (
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

// Keep the standalone Blob fixture usable without Claude Science. With an
// explicit source, exercise the download API from the pinned client instead.
func (m *manager) downloadClient() (map[string][]byte, string) {
	m.t.Helper()
	source := os.Getenv("CS_MANAGER_E2E_SOURCE")
	if source == "" {
		return nil, ""
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(m.repo, source)
	}
	cli, err := os.ReadFile(filepath.Join(source, "Contents/Resources/bin/claude-science"))
	m.check(err)
	picker, err := os.ReadFile(filepath.Join(m.repo, "resources/workspace/folder-picker.js"))
	m.check(err)
	_, assets, err := workspaceassets.Build(cli, picker)
	m.check(err)
	for name := range assets {
		if strings.HasPrefix(name, "assets/index-hy9frvzd-cs-local-") && strings.HasSuffix(name, ".js") {
			return assets, "/" + name
		}
	}
	m.t.Fatal("missing published download client")
	return nil, ""
}

func (m *manager) testDownloads() {
	m.t.Helper()
	const payload = "synthetic workspace artifact\n"
	assets, client := m.downloadClient()
	redirected := make(chan struct{}, 1)
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="foreign.txt"`)
		fmt.Fprint(w, "foreign fixture")
	}))
	m.t.Cleanup(foreign.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asset, ok := assets[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(r.URL.Path)))
			_, _ = w.Write(asset)
			return
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			if client != "" {
				http.SetCookie(w, &http.Cookie{Name: "session", Value: "fixture", Path: "/", HttpOnly: true})
				w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline' blob: data:; connect-src 'self'")
				fmt.Fprintf(w, `<div id="root"></div><a id="blocked" download href="/elsewhere">Other origin</a><button id="save">Download</button><script type="module">
				import {g as api} from %q;
				const save = document.getElementById('save');
				save.onclick = () => api.downloadArtifactToFile('sample');
				save.dataset.ready = '1';
				</script>`, client)
				return
			}
			fmt.Fprint(w, `<a id="blocked" download href="/elsewhere">Other origin</a><button id="save">Download</button><script>
			save.onclick = () => { const u = URL.createObjectURL(new Blob(['synthetic workspace artifact\n'], {type:'text/plain'})); const a = document.createElement('a'); a.href = u; a.download = 'sample.txt'; document.body.append(a); a.click(); a.remove(); URL.revokeObjectURL(u); };
			save.dataset.ready = '1';
			</script>`)
		case "/elsewhere":
			select {
			case redirected <- struct{}{}:
			default:
			}
			http.Redirect(w, r, foreign.URL+"/file", http.StatusFound)
		case "/api/artifacts/sample":
			if cookie, err := r.Cookie("session"); err != nil || cookie.Value != "fixture" {
				http.Error(w, "missing session cookie", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="sample.txt"`)
			fmt.Fprint(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	m.t.Cleanup(server.Close)
	m.downloadFixture = server.URL
	dir := filepath.Join(m.root, "downloads")
	m.check(os.Mkdir(dir, 0700))
	original := filepath.Join(dir, "sample.txt")
	m.check(os.WriteFile(original, []byte("original"), 0600))
	m.launch("download", false)
	m.page = m.waitWindow("page", 20*time.Second).ID
	m.waitScript("download fixture", `return document.getElementById('save')?.dataset.ready === '1'`)
	m.require(m.script(`document.getElementById('blocked').click(); return true`), "cross-origin fixture click failed")
	select {
	case <-redirected:
	case <-time.After(5 * time.Second):
		m.t.Fatal("WebKit did not request the redirect fixture")
	}
	// Allow the native delegate to finish the first download before firing
	// another navigation, which could cancel it and mask a policy failure.
	select {
	case <-time.After(time.Second):
	case <-m.done:
		m.t.Fatal("Manager exited during the redirect check")
	}
	_, err := os.Stat(filepath.Join(m.root, "revealed"))
	m.require(os.IsNotExist(err), "Finder received a cross-origin download")
	m.require(m.script(`document.getElementById('save').click(); return true`), "download click failed")
	m.wait("completed download handoff", 20*time.Second, func() bool {
		b, _ := os.ReadFile(filepath.Join(m.root, "revealed"))
		return string(b) == "sample (2).txt"
	})
	for name, want := range map[string]string{"sample.txt": "original", "sample (2).txt": payload} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		m.check(err)
		m.require(string(b) == want, "unexpected downloaded bytes or original file replaced")
	}
	entries, err := os.ReadDir(dir)
	m.check(err)
	files := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			files++
		}
	}
	m.require(files == 2, "unexpected file from cross-origin download")
}
