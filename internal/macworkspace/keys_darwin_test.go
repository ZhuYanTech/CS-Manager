//go:build darwin

package macworkspace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func TestManagerKeyFilePreflight(t *testing.T) {
	data := t.TempDir()
	if err := checkManagerKeyFile(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "operon-cli.db"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkManagerKeyFile(data); err == nil {
		t.Fatal("missing key alongside a database must block launch")
	}
	key := filepath.Join(data, "encryption.key")
	if err := os.WriteFile(key, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkManagerKeyFile(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(key, filepath.Join(data, "other")); err != nil {
		t.Fatal(err)
	}
	if err := checkManagerKeyFile(data); err == nil {
		t.Fatal("key with multiple hard links must block launch")
	}
}

func TestManagerKeyStorageUpgrade(t *testing.T) {
	dir := t.TempDir()
	p := Prefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	source := science.PinnedSource()
	digest := strings.Repeat("a", 64)
	for _, tc := range []struct {
		rev             int
		name, asar      string
		valid, reusable bool
	}{
		{3, "Claude Science.app", digest, true, false},
		{3, workspaceBundleName, "", false, false},
		{4, workspaceBundleName, "", true, false},
		{4, "Claude Science.app", digest, false, false},
		{4, workspaceBundleName, digest, false, false},
		{5, workspaceBundleName, "", true, false},
		{6, workspaceBundleName, "", true, false},
		{7, workspaceBundleName, "", true, false},
		{8, workspaceBundleName, "", true, false},
		{9, workspaceBundleName, "", true, false},
		{10, workspaceBundleName, "", true, false},
		{11, workspaceBundleName, "", true, false},
		{runtimeRevision, workspaceBundleName, "", true, true},
		{runtimeRevision + 1, workspaceBundleName, "", false, false},
	} {
		app := filepath.Join(dir, tc.name)
		raw, err := json.Marshal(buildReceipt{Schema: 1, Runtime: tc.rev, Base: p.Base, Model: p.Model, Source: source, CLI: digest, ASAR: tc.asar, Candidate: science.Identity{Version: source.Version, CDHash: strings.Repeat("b", 40)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(receiptPath(app), raw, 0600); err != nil {
			t.Fatal(err)
		}
		receipt, err := readBuildReceipt(app)
		if (err == nil) != tc.valid || receipt.matchesWorkspace(p, source) != tc.reusable {
			t.Errorf("rev %d, %s, asar=%t: valid=%t reusable=%t", tc.rev, tc.name, tc.asar != "", err == nil, receipt.matchesWorkspace(p, source))
		}
	}
}

// Run the cold-restart and session checks only against this private test home.
func TestManagerPrivateKeyColdRestart(t *testing.T) {
	if os.Getenv("CS_TEST_MANAGER_RESTART") != "1" {
		t.Skip("requires installed signed 0.1.76 and native local service")
	}
	t.Run("Direct", func(t *testing.T) { testManagerRestart(t, false) })
	t.Run("ManagerProvider", func(t *testing.T) { testManagerRestart(t, true) })
}

func testManagerRestart(t *testing.T, managed bool) {
	root, err := os.MkdirTemp("/private/tmp", "csm-keys-")
	if err != nil {
		t.Fatal(err)
	}
	prev, previousChildren := science.SupportDir, workspaceChildren
	workspaceChildren = &workspaceProcesses{}
	science.SupportDir = func() (string, error) { return filepath.Join(root, "support"), nil }
	defer func() { science.SupportDir, workspaceChildren = prev, previousChildren }()
	layout, err := UserLayout()
	if err != nil {
		t.Fatal(err)
	}
	interrupt, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer func() {
		if err := workspaceChildren.finishTest(layout); err != nil {
			t.Error(err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	}()
	var catalogs atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/v1/models?limit=100" {
			t.Error("unexpected request to provider")
			http.Error(w, "unexpected request", 400)
			return
		}
		catalogs.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"test-local-model","display_name":"Synthetic model"}],"has_more":false}`)
	}))
	defer provider.Close()
	ctx, cancel := context.WithTimeout(interrupt, 4*time.Minute)
	defer cancel()
	p := Prefs{Base: provider.URL, Model: "test-local-model"}
	if managed {
		if err := PrepareHome(layout); err != nil {
			t.Fatal(err)
		}
		p.Base, p.Source, p.Provider = ManagedOrigin, science.InstalledPath(), strings.Repeat("a", 64)
		// Exercise the same private socket without loading a desktop subscription.
		bridge, err := Listen(layout.Home, p.Provider, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/models" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[{"id":"test-local-model"}],"has_more":false}`)
		}))
		if err != nil {
			t.Fatal(err)
		}
		defer bridge.Close()
	}
	app, _, err := Prepare(ctx, science.InstalledPath(), p, func(detail string) { t.Log(detail) })
	if err != nil {
		t.Fatal(err)
	}
	if n := catalogs.Load(); (!managed && n != 1) || (managed && n != 0) {
		t.Fatalf("preparation made %d unexpected catalog requests", n)
	}
	data := filepath.Join(layout.Home, ".claude-science")
	key := filepath.Join(data, "encryption.key")
	var first os.FileInfo
	var previous daemonStatus
	for i := 1; i <= 2; i++ {
		t.Logf("cold launch %d started at %s", i, time.Now().Format(time.RFC3339))
		link, state, err := Launch(ctx, app, layout, p.Model)
		if err != nil || !state.Running || link == "" {
			t.Fatalf("cold launch %d: running=%t, err=%v", i, state.Running, err)
		}
		status, err := inspectDaemon(ctx, app, layout.Home)
		if err != nil || !status.Running || status.PID == previous.PID || status.StartedAt == previous.StartedAt {
			t.Fatalf("expected a fresh daemon on launch %d: %v", i, err)
		}
		if err := checkWorkspaceSession(ctx, app, status, p.Model, i == 2); err != nil {
			t.Fatal(err)
		}
		previous = status
		// A separate process must not acquire an exclusive maintenance lock
		// between detached startup and an authenticated shutdown.
		if lock, err := lockWorkspace(layout.Home); err == nil {
			lock.Close()
			t.Fatal("daemon did not hold the maintenance lock")
		}
		if err := Stop(ctx); err != nil {
			t.Fatal(err)
		}
		lock, err := lockWorkspace(layout.Home)
		if err != nil {
			t.Fatal("maintenance lock not released after shutdown", err)
		}
		lock.Close()
		info, err := os.Lstat(key)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() == 0 {
			t.Fatal("missing or unsafe key file")
		}
		if first != nil && (!os.SameFile(first, info) || !first.ModTime().Equal(info.ModTime())) {
			t.Fatal("existing encryption key changed")
		}
		first = info
		log, err := os.ReadFile(filepath.Join(data, "logs", "spawn.log"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(log)), "keychain") {
			t.Fatal("unexpected Keychain operation in daemon log")
		}
		t.Logf("cold launch %d stopped at %s, private key preserved", i, time.Now().Format(time.RFC3339))
	}
	t.Logf("provider requests including native settings checks: %d catalog GETs", catalogs.Load())
}
