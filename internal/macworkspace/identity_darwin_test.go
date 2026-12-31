//go:build darwin

package macworkspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func TestWorkspaceRequiresCurrentRuntimeForReuse(t *testing.T) {
	p := Prefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	source := science.PinnedSource()
	r := buildReceipt{Base: p.Base, Model: p.Model, Source: source}
	if r.matchesWorkspace(p, source) {
		t.Fatal("candidate built before local model routing should be rebuilt")
	}
	r.Runtime = 6
	if r.matchesWorkspace(p, source) {
		t.Fatal("legacy script-based candidate should be rebuilt")
	}
	r.Runtime = 7
	if r.matchesWorkspace(p, source) {
		t.Fatal("revision 7 daemon requires a restart")
	}
	r.Runtime = runtimeRevision
	if !r.matchesWorkspace(p, source) {
		t.Fatal("verified candidate with matching runtime and settings should be reused")
	}
}

func TestWorkspaceBindsLegacyModelToPreviousCandidate(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".claude-science")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "cs-local-model.json")
	previous := buildReceipt{Base: "http://127.0.0.1:40001", Model: "original"}
	if err := bindLegacyModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"model":"workspace-selection","effort":"high"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyModel(home, buildReceipt{Base: "http://127.0.0.1:40002", Model: "replacement"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]string
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	if state["model"] != "workspace-selection" || state["effort"] != "high" ||
		state["configuredOrigin"] != previous.Base || state["configuredModel"] != previous.Model {
		t.Fatalf("unexpected model migration: %+v", state)
	}
}

func TestWorkspaceReceiptRecognizesOnlyKnownBuildVersions(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Claude Science.app")
	for _, tc := range []struct {
		name, candidateVersion string
		source                 science.Identity
		ok                     bool
	}{
		{"current", science.Version, science.PinnedSource(), true},
		{"legacy for status and stop", "0.1.75", legacySource, true},
		{"mixed", "0.1.75", science.PinnedSource(), false},
		{"unreviewed", "0.1.77", science.Identity{Version: "0.1.77", CDHash: science.PinnedSource().CDHash, Official: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := buildReceipt{Schema: 1, Base: "http://127.0.0.1:4321", Model: "local-model", Source: tc.source,
				Candidate: science.Identity{Version: tc.candidateVersion, CDHash: strings.Repeat("c", 40)},
				CLI:       strings.Repeat("a", 64), ASAR: strings.Repeat("b", 64)}
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receiptPath(app), b, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readBuildReceipt(app); (err == nil) != tc.ok {
				t.Fatalf("receipt accepted=%t, want %t: %v", err == nil, tc.ok, err)
			}
		})
	}
}
