//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	source := pinnedEscapeSourceIdentity()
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
		{escapeRuntimeRevision, workspaceBundleName, "", true, true},
		{escapeRuntimeRevision + 1, workspaceBundleName, "", false, false},
	} {
		app := filepath.Join(dir, tc.name)
		raw, err := json.Marshal(escapeBuildReceipt{Schema: 1, Runtime: tc.rev, Base: p.Base, Model: p.Model, Source: source, CLI: digest, ASAR: tc.asar, Candidate: appIdentity{Version: source.Version, CDHash: strings.Repeat("b", 40)}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(escapeReceiptPath(app), raw, 0600); err != nil {
			t.Fatal(err)
		}
		receipt, err := readEscapeReceipt(app)
		if (err == nil) != tc.valid || receipt.matchesWorkspace(p, source) != tc.reusable {
			t.Errorf("rev %d, %s, asar=%t: valid=%t reusable=%t", tc.rev, tc.name, tc.asar != "", err == nil, receipt.matchesWorkspace(p, source))
		}
	}
}

// Exercise the actual Manager home after the builder has discarded its smoke
// home. Never open a WebView, consume a link or contact a real model service.
func TestManagerPrivateKeyColdRestart(t *testing.T) {
	if os.Getenv("CS_TEST_MANAGER_RESTART") != "1" {
		t.Skip("requires installed signed 0.1.76 and native local service")
	}
	root, err := os.MkdirTemp("/private/tmp", "csm-keys-")
	if err != nil {
		t.Fatal(err)
	}
	prev := escapeSupportDir
	escapeSupportDir = func() (string, error) { return filepath.Join(root, "support"), nil }
	defer func() { escapeSupportDir = prev }()
	defer func() {
		if t.Failed() {
			t.Log("isolated diagnostic directory:", root)
		} else {
			os.RemoveAll(root)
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
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	p := escapePrefs{Base: provider.URL, Model: "test-local-model"}
	app, layout, err := ensureEscapeCandidate(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	// The builder and the native settings checks each read the catalog.
	if catalogs.Load() == 0 {
		t.Fatal("no provider catalog request during preparation")
	}
	data := filepath.Join(layout.home, ".claude-science")
	key := filepath.Join(data, "encryption.key")
	var first os.FileInfo
	for i := 1; i <= 2; i++ {
		t.Logf("cold launch %d started at %s", i, time.Now().Format(time.RFC3339))
		link, state, err := launchEscapeWorkspace(ctx, app, layout, p.Model)
		if err != nil || !state.Running || link == "" {
			_ = stopEscapeWorkspace(ctx)
			t.Fatalf("cold launch %d: running=%t, err=%v", i, state.Running, err)
		}
		if err := stopEscapeWorkspace(ctx); err != nil {
			t.Fatal(err)
		}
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
