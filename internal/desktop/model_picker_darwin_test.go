package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/egoist/mygo/ui"
)

func TestPickerSourceGroups(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error("unexpected request")
			rw.WriteHeader(403)
			return
		}
		calls.Add(1)
		fmt.Fprint(rw, `{"data":[{"id":"gpt-main"},{"id":"other"}]}`)
	}))
	defer server.Close()
	api := modelPrefs{Base: server.URL + "/v1", Model: "gpt-main", Protocol: localmodel.Responses}
	missing := api
	missing.Model = "missing"
	chat := modelPrefs{Protocol: chatGPTProtocol, Model: "gpt-main", Effort: "high"}
	magpie := modelPrefs{Base: "http://127.0.0.1:3425/v1", Model: "gpt-main", Protocol: magpieProtocol}
	w, finish := newSubscriptionWindow(t)
	w.subscription.catalog = subscriptionFixture()
	w.subscription.elapsed = time.Millisecond
	w.gateway = gatewaySource{base: magpie.Base, version: "1.0.0", ids: []string{magpie.Model, "gateway-id"}, elapsed: time.Millisecond}
	w.library = modelLibrary{file: filepath.Join(t.TempDir(), "models.json"), items: []modelPrefs{missing, api, chat, magpie}}
	key := localmodel.APIKey{Value: "example"}
	w.rememberKey(api, key)
	w.rememberKey(missing, key)
	w.applyPreferred()
	w.checkModelOptions()
	finish()
	finish()
	groups := w.modelGroups()
	if calls.Load() != 1 || len(groups) != 3 || w.modelReady() || len(groups[0].options) != 2 || len(groups[1].options) != 2 || len(groups[2].options) != 2 {
		t.Fatalf("requests=%d groups=%v", calls.Load(), groups)
	}
	screen := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Padding(20).Children(func() { w.modelPickerView(c) }) }, 460, 420)
	clickControl(t, screen, ui.RolePopUpButton, "首选模型")
	if !screen.HasText("Magpie") || !screen.HasText("ChatGPT 订阅") || !screen.HasText("自定义 API") {
		t.Fatal(screen.Texts())
	}
	if err := screen.Click("other"); err != nil {
		t.Fatal(err)
	}
	finish()
	screen.Frame()
	if !w.modelReady() || w.customRoute().choice.Model != "other" || w.customRoute().key != key || w.sessionKeys[chat].Value != "" || w.sessionKeys[magpie].Value != "" {
		t.Fatal("picker changed credential scope or selected a different source")
	}
	data, err := os.ReadFile(w.library.file)
	if err != nil || strings.Contains(string(data), key.Value) {
		t.Fatal("credential persisted")
	}
	clickControl(t, screen, ui.RolePopUpButton, "首选模型")
	screen.Key(0, ui.KeyEnd)
	screen.Key(0, ui.KeyEnter)
	finish()
	if !w.modelReady() || w.customRoute().choice.Model != "gateway-id" || w.customRoute().key.Value != "" {
		t.Fatal("gateway choice inherited API key")
	}
}

func TestPickerDropsObsoleteProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, `{"data":[{"id":"local"}]}`)
	}))
	defer server.Close()
	w, finish := newSubscriptionWindow(t)
	p := modelPrefs{Base: server.URL + "/v1", Model: "local", Protocol: localmodel.OpenAI}
	w.library.items = []modelPrefs{p}
	w.applyPreferred()
	w.checkModelOptions()
	w.rememberKey(p, localmodel.APIKey{Value: "changed"})
	finish()
	finish()
	if w.modelReady() || len(w.modelGroups()) != 0 {
		t.Fatal("stale probe reused after key change")
	}
}

func TestPickerLegacyCatalog(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/v1/models?limit=100" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Error("unexpected legacy connection request")
		}
		if calls.Add(1) > 1 {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(rw, `{"data":[{"id":"main"},{"id":"other"}]}`)
	}))
	defer server.Close()
	w, finish := newSubscriptionWindow(t)
	w.saved = macworkspace.Prefs{Base: server.URL}
	w.draft = w.saved
	w.checkModelOptions()
	if w.checkingModels() || len(w.modelGroups()) != 0 {
		t.Fatal("an unconfigured default address must not be probed")
	}
	w.saved.Model = "main"
	w.draft = w.saved
	w.checkModelOptions()
	if w.modelReady() {
		t.Fatal("a saved service was marked available while checking it")
	}
	finish()
	groups := w.modelGroups()
	if !w.modelReady() || len(groups) != 1 || len(groups[0].options) != 2 {
		t.Fatalf("missing legacy models: %+v", groups)
	}
	w.chooseModel(groups[0].options[1])
	if w.draft.Model != "other" || !w.customRoute().manual || w.saved.Model != "main" || len(w.library.items) > 0 {
		t.Fatal("switching changed the saved connection before launch")
	}
	w.checkModelOptions()
	finish()
	if w.modelReady() || len(w.modelGroups()) != 0 {
		t.Fatal("stale legacy connection after 401")
	}
}
