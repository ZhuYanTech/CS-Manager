package managere2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"
)

func (m *manager) testDownloads() {
	m.t.Helper()
	const payload = "synthetic workspace artifact\n"
	redirected := make(chan struct{}, 1)
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="foreign.txt"`)
		fmt.Fprint(w, "foreign fixture")
	}))
	m.t.Cleanup(foreign.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<a id="blocked" download href="/elsewhere">Other origin</a><button id="save">Download</button><script>
			save.onclick = () => { const u = URL.createObjectURL(new Blob(['synthetic workspace artifact\n'], {type:'text/plain'})); const a = document.createElement('a'); a.href = u; a.download = 'sample.txt'; document.body.append(a); a.click(); a.remove(); URL.revokeObjectURL(u); };
			</script>`)
		case "/elsewhere":
			select {
			case redirected <- struct{}{}:
			default:
			}
			http.Redirect(w, r, foreign.URL+"/file", http.StatusFound)
		case "/artifact":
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
	m.waitScript("download fixture", `return !!document.getElementById('save')`)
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
