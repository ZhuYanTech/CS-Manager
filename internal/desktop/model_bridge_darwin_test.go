package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func TestOriginalWorkspaceOnlyUsesSelectedCatalog(t *testing.T) {
	dir, err := os.MkdirTemp("/private/tmp", "csm-bridge-")
	if err == nil {
		t.Cleanup(func() { os.RemoveAll(dir) })
	}
	if err != nil {
		t.Fatal(err)
	}
	prev := science.SupportDir
	science.SupportDir = func() (string, error) { return filepath.Join(dir, "support"), nil }
	t.Cleanup(func() { science.SupportDir = prev })
	for _, protocol := range []string{localmodel.OpenAI, localmodel.Anthropic, localmodel.Responses, magpieProtocol, chatGPTProtocol} {
		t.Run(protocol, func(t *testing.T) {
			key := localmodel.APIKey{Value: "test-only-api-secret"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("only discovery allowed")
					w.WriteHeader(405)
					return
				}
				if r.URL.Path == "/" && protocol == magpieProtocol {
					if r.Header.Get("Authorization") != "" {
						t.Error("secret leaked during discovery")
					}
					fmt.Fprint(w, `{"name":"magpie","version":"1.0.0","apis":["/v1/chat/completions"]}`)
					return
				}
				if r.URL.Path != "/v1/models" || protocol == chatGPTProtocol {
					t.Error("unexpected request")
					w.WriteHeader(404)
					return
				}
				if protocol == localmodel.Anthropic {
					if r.Header.Get("x-api-key") != key.Value {
						t.Error("missing auth header")
					}
				} else if r.Header.Get("Authorization") != "Bearer "+key.Value {
					t.Error("missing expected key")
				}
				fmt.Fprint(w, `{"data":[{"id":"first"},{"id":"selected"}]}`)
			}))
			defer server.Close()
			p := modelPrefs{Base: server.URL + "/v1", Model: "selected", Protocol: protocol}
			w := window{page: homePage, ready: true, workspaceMode: localWorkspaceMode}
			if protocol == chatGPTProtocol {
				p.Base = ""
				w.subscription = &subscriptionSource{catalog: chatgpt.Catalog{Models: []chatgpt.Model{{ID: "selected"}}}, elapsed: 1}
			} else {
				w.rememberKey(p, key)
			}
			w.library.items = []modelPrefs{p}
			w.applyPreferred()
			if w.launchBlock() == "" {
				t.Fatal("custom mode must require an installation")
			}
			w.state = science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}
			if reason := w.launchBlock(); reason != "" {
				t.Fatal(reason)
			}
			prefs, b, err := w.customRoute().prepare(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if b == nil {
				t.Fatal("missing private provider")
			}
			defer b.Close()
			data, _ := json.Marshal(prefs)
			if strings.Contains(string(data), key.Value) || prefs.Model != p.Model || prefs.Base != macworkspace.ManagedOrigin || prefs.Provider == "" {
				t.Fatal("incorrect private provider settings")
			}
			layout, _ := macworkspace.UserLayout()
			socket := macworkspace.ModelSocket(layout.Home, prefs.Provider)
			if info, err := os.Stat(socket); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("expected private socket")
			}
			ids, err := localmodel.SocketCatalog(t.Context(), socket)
			if err != nil || !slices.Contains(ids, p.Model) {
				t.Fatal("model missing", err)
			}
			if err = b.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := localmodel.SocketCatalog(t.Context(), socket); err == nil {
				t.Fatal("inactive socket should never fall back to another provider")
			}
		})
	}
}

func TestOnlySameSubscriptionReattaches(t *testing.T) {
	c := modelPrefs{Protocol: chatGPTProtocol, Model: "chosen", Effort: "low"}
	w := window{workspaceMode: localWorkspaceMode, ready: true, state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
	w.library.items = []modelPrefs{c}
	w.workspace = macworkspace.State{Running: true, Configured: true}
	w.saved = macworkspace.Prefs{Base: macworkspace.ManagedOrigin, Provider: providerID(c, c.Protocol), Model: c.Model}
	w.draft = w.saved
	if w.canVisitWorkspace() {
		t.Fatal("disconnected provider reported ready")
	}
	w.subscription = &subscriptionSource{catalog: chatgpt.Catalog{Models: []chatgpt.Model{{ID: "chosen"}}}, elapsed: 1}
	if !w.canVisitWorkspace() || w.launchBlock() != "" {
		t.Fatal("exact selection cannot reconnect")
	}
	w.library.items[0].Effort = "high"
	if w.canVisitWorkspace() {
		t.Fatal("changed selection silently rebound to live daemon")
	}
}

func TestCompatibleMagpieUsesOriginalRoute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/" {
			t.Error("unexpected gateway request")
		}
		fmt.Fprint(w, `{"name":"magpie","version":"0.1.7941","apis":["/v1/chat/completions","/v1/messages"]}`)
	}))
	defer server.Close()
	r := modelRoute{choice: modelPrefs{Base: server.URL + "/v1", Model: "a/b", Protocol: magpieProtocol}}
	p, b, err := r.prepare(t.Context(), "")
	if err != nil || b != nil || p.Provider != "" || p.Base != server.URL || p.Model != "a/b" {
		t.Fatal("Magpie direct route missing", err)
	}
}

func TestSubscriptionCommandUsesOnlyExplicitInput(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "local-cli-fixture")
	t.Setenv("OPENAI_API_KEY", "never-forward")
	t.Setenv("CODEX_HOME", "never-forward")
	const script = `#!/bin/sh
set -eu
test -z "${OPENAI_API_KEY-}${CODEX_HOME-}"
test "$1" = exec
test "$PWD" -ef "$TMPDIR"
case "$*" in *--ephemeral*--ignore-user-config*--sandbox\ read-only*--model\ selected*--disable\ shell_tool*--effort\ medium*) ;; *) exit 2 ;; esac
case "$*" in *only-on-stdin*) exit 3 ;; esac
while test "$#" -gt 0; do
 if test "$1" = --output-last-message; then file="$2"; fi
 shift
done
grep -q only-on-stdin
printf 'fixture-output' > "$file"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := runSubscription(t.Context(), bin, "selected", "medium", []localmodel.Message{{Role: "user", Content: "only-on-stdin"}}, nil)
	if err != nil || got != "fixture-output" {
		t.Fatalf("fixture: %q %v", got, err)
	}
}
