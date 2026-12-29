package main

import (
	"bytes"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func clickControl(t *testing.T, screen *ui.Tester, role ui.Role, label string) {
	t.Helper()
	a, ok := screen.AccessByRole(role, label)
	r := a.Bounds
	if !ok || a.Disabled || r.W <= 0 || r.H <= 0 {
		t.Fatalf("%q unavailable at %v in %q", label, r, screen.Texts())
	}
	screen.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// Configuration and diagnostics are available without a separate chat surface.
func assertNoChat(t *testing.T, s *ui.Tester) {
	t.Helper()
	for _, a := range s.AccessAll() {
		switch a.Name {
		case "工作区", "打开工作区", "新对话", "添加文件", "发送", "消息", "对话记录", "导出", "开始测试":
			t.Errorf("unexpected chat control %q", a.Name)
		}
	}
}

func assertCatalogStatus(t *testing.T, s *ui.Tester, elapsed time.Duration) {
	t.Helper()
	latency := fmt.Sprintf(" · %d ms", elapsed.Milliseconds())
	if elapsed < time.Millisecond {
		latency = " · <1 ms"
	}
	dot, ok := s.Find("模型目录可用")
	if elapsed <= 0 || !ok || dot.W <= 0 || dot.H <= 0 || !s.HasText(latency) {
		t.Fatalf("missing catalog indicator or latency %q: %v", latency, s.Texts())
	}
}

func TestCatalogLatencyWithinOneClockTick(t *testing.T) {
	elapsed := catalogLatency(0)
	if elapsed <= 0 || elapsed >= time.Millisecond || catalogLatency(5*time.Millisecond) != 5*time.Millisecond {
		t.Fatal("a completed read must be distinct from an unchecked connection")
	}
	screen := ui.NewTester(func(c *ui.Context) { connectionStatus(c, elapsed, "已获取模型") }, 500, 80)
	assertCatalogStatus(t, screen, elapsed)
}

func BenchmarkModelLibraryFrame(b *testing.B) {
	for _, count := range []int{20, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			w := window{page: modelsPage}
			for i := range count {
				w.library.items = append(w.library.items, modelPrefs{Base: "http://127.0.0.1:3425/v1", Model: fmt.Sprintf("local/model-%d", i), Protocol: localmodel.OpenAI})
			}
			s := ui.NewTester(w.view, 850, 640)
			b.ReportAllocs()
			for b.Loop() {
				s.Frame()
			}
		})
	}
}

func TestNavigationAndModelLibrary(t *testing.T) {
	file := filepath.Join(t.TempDir(), "models.json")
	updates := make(chan func(), 1)
	w := window{page: homePage, library: loadModels(file), homeTask: activity{operation: reading, notice: "正在检查版本…"}, post: func(fn func()) { updates <- fn }}
	s := ui.NewTester(w.view, 690, 480)
	finish := func() {
		t.Helper()
		if !w.blocksClose() {
			t.Fatal("write should block quit")
		}
		select {
		case fn := <-updates:
			fn()
		case <-time.After(3 * time.Second):
			t.Fatal("model write did not complete")
		}
		s.Frame()
		if w.modelTask.failed || w.blocksClose() {
			t.Fatal(w.modelTask)
		}
	}
	if runtime.GOOS == "darwin" {
		clickControl(t, s, ui.RoleButton, "设置")
	} else if err := s.Click(modelsPage); err != nil {
		t.Fatal(err)
	}
	assertNoChat(t, s)
	if w.page != modelsPage || !s.HasText("获取模型") || s.HasText("正在检查版本…") {
		t.Fatal(s.Texts())
	}
	clickControl(t, s, ui.RoleTextField, "Base URL")
	s.Type("http://localhost:3425/v1")
	clickControl(t, s, ui.RoleComboBox, "模型 ID")
	s.Type("demo")
	if err := s.Click(aboutPage); err != nil || !s.HasText("检查管理器更新") {
		t.Fatal(err, s.Texts())
	}
	if err := s.Click(modelsPage); err != nil || w.library.edit.Model != "demo" {
		t.Fatal("draft lost", err, s.Texts())
	}
	clickControl(t, s, ui.RoleButton, "保存模型")
	finish()
	clickControl(t, s, ui.RoleButton, "复制模型 ID")
	if s.Clipboard() != "demo" {
		t.Fatal(s.Clipboard())
	}
	clickControl(t, s, ui.RoleButton, "添加模型")
	clickControl(t, s, ui.RoleComboBox, "模型 ID")
	s.Type("second")
	clickControl(t, s, ui.RoleButton, "保存模型")
	finish()
	clickControl(t, s, ui.RoleButton, "设为首选")
	finish()
	loaded := loadModels(file)
	if loaded.loadErr != nil || len(loaded.items) != 2 || loaded.items[0].Model != "second" {
		t.Fatal(loaded)
	}
	clickControl(t, s, ui.RoleButton, "编辑模型")
	clickControl(t, s, ui.RoleButton, "移除模型")
	s.Key(0, ui.KeyEscape)
	if w.confirm != "" || w.blocksClose() || len(w.library.items) != 2 {
		t.Fatal("escape did not cancel")
	}
	clickControl(t, s, ui.RoleButton, "移除模型")
	clickControl(t, s, ui.RoleButton, "确认移除")
	finish()
	if got := loadModels(file); len(got.items) != 1 || got.items[0].Model != "demo" {
		t.Fatal(got)
	}
}

func TestCatalogBrowseSearchAndManualID(t *testing.T) {
	w := window{page: modelsPage}
	w.library.begin(-1)
	e := w.library.edit
	e.ids = []string{"local/alpha", "local/beta"}
	s := ui.NewTester(w.view, 690, 440)
	clickControl(t, s, ui.RoleComboBox, "模型 ID")
	if !s.HasText("local/alpha") || !s.HasText("local/beta") {
		t.Fatal(s.Texts())
	}
	if err := s.Click("local/beta"); err != nil || e.Model != "local/beta" {
		t.Fatal(err, e.Model, s.Texts())
	}
	clickControl(t, s, ui.RoleComboBox, "模型 ID")
	s.Key(ui.Cmd, ui.KeyA)
	s.Type("alp")
	if !s.HasText("local/alpha") || s.HasText("local/beta") {
		t.Fatal(s.Texts())
	}
	s.Key(0, ui.KeyDown)
	s.Key(0, ui.KeyEnter)
	if e.Model != "local/alpha" {
		t.Fatal(e.Model)
	}
	s.Key(ui.Cmd, ui.KeyA)
	s.Type("custom/model")
	s.Key(0, ui.KeyTab)
	if e.Model != "custom/model" {
		t.Fatal("manual ID lost", e.Model)
	}
	clickControl(t, s, ui.RoleTextField, "Base URL")
	s.Type("2")
	if len(e.ids) > 0 {
		t.Fatal("stale catalog after address edit")
	}
}

func TestLegacyModelAndValidation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "models.json")
	legacy := `{"Base":"localhost:3425","Model":"demo"}`
	if err := os.WriteFile(file, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	m := loadModels(file)
	want := modelPrefs{Base: "http://127.0.0.1:3425/v1", Model: "demo", Protocol: localmodel.Anthropic}
	if m.loadErr != nil || len(m.items) != 1 || m.items[0] != want {
		t.Fatal(m)
	}
	m.begin(-1)
	for _, bad := range []modelPrefs{{Base: "localhost:3425/v1/", Model: "demo", Protocol: localmodel.Anthropic}, {Base: "http://example.com", Model: "m", Protocol: localmodel.OpenAI}, {Base: want.Base, Model: "bad id", Protocol: localmodel.OpenAI}} {
		m.edit.modelPrefs = bad
		if _, err := m.updated(); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	m.begin(0)
	m.edit.Model = "edited"
	next, err := m.updated()
	if err != nil || next[0].Model != "edited" || m.items[0] != want {
		t.Fatal(next, err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != legacy {
		t.Fatal("editing modified original")
	}
	if err := os.WriteFile(file, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if bad := loadModels(file); bad.loadErr == nil || bad.edit != nil {
		t.Fatal("must not overwrite unreadable data")
	}
}

func TestTrayIconAndActions(t *testing.T) {
	data, err := trayPNG()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatal("invalid tray image", err)
	}
	ink := 0
	for y := range 32 {
		for x := range 32 {
			r, g, b, a := img.At(x, y).RGBA()
			if r|g|b != 0 {
				t.Fatal("icon is not monochrome")
			}
			if a != 0 {
				ink++
			}
		}
	}
	if ink < 100 || ink > 800 {
		t.Fatal("unexpected icon coverage", ink)
	}
	w := window{page: homePage}
	shown := 0
	show := func() { shown++ }
	menu := w.trayMenu(show)
	if menu.ItemByID("desk") != nil || menu.ItemByID("copy") != nil || menu.ItemByID("launch") != nil || menu.ItemByID("quit").Role != mygo.RoleQuit {
		t.Fatal("wrong empty menu")
	}
	menu.ItemByID("models").Click(nil, nil)
	if shown != 1 || w.page != modelsPage {
		t.Fatal("menu did not show models")
	}
	w.confirm = "remove-model"
	menu.ItemByID("update").Click(nil, nil)
	if w.page != modelsPage || w.managerTask.busy() || shown != 2 {
		t.Fatal("lost pending confirmation")
	}
	w.state.Installed.Official = true
	w.library.items = []modelPrefs{{Model: "demo"}}
	menu = w.trayMenu(show)
	if menu.ItemByID("desk") != nil || menu.ItemByID("copy") == nil || (runtime.GOOS == "darwin" && menu.ItemByID("launch") == nil) {
		t.Fatal("missing contextual command")
	}
}

func TestNoDuplicateManagerUpdate(t *testing.T) {
	w := window{}
	w.setManagerVersion("999.0.0")
	s := ui.NewTester(w.about, 462, 432)
	if !s.HasText("通过 npm 更新") {
		t.Fatal(s.Texts())
	}
	w.npmInstalled = w.npmLatest
	w.setManagerVersion(w.npmLatest)
	s.Frame()
	if s.HasText("通过 npm 更新") || !strings.Contains(strings.Join(s.Texts(), " "), "cs-manager 启动新版") {
		t.Fatal(s.Texts())
	}
}

func TestModelCatalogLatencyOnlyReadsSelectedAPI(t *testing.T) {
	for _, protocol := range []string{localmodel.OpenAI, localmodel.Responses, localmodel.Anthropic} {
		t.Run(protocol, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if calls.Add(1) != 1 || r.Method != http.MethodGet || r.RequestURI != "/v1/models" || r.ContentLength != 0 {
					t.Error("only a single catalog GET is allowed")
					rw.WriteHeader(http.StatusBadRequest)
					return
				}
				wantBearer, wantKey := "Bearer demo-value", ""
				if protocol == localmodel.Anthropic {
					wantBearer, wantKey = "", "demo-value"
				}
				if r.Header.Get("Authorization") != wantBearer || r.Header.Get("x-api-key") != wantKey {
					t.Error("wrong catalog authentication method")
				}
				fmt.Fprint(rw, `{"data":[{"id":"demo"}]}`)
			}))
			defer server.Close()
			w, finish := newSubscriptionWindow(t)
			w.page = modelsPage
			e := w.library.edit
			e.Protocol, e.Base, e.key.Value = protocol, server.URL, "demo-value"
			screen := ui.NewTester(w.view, 690, 448)
			assertNoChat(t, screen)
			clickControl(t, screen, ui.RoleButton, "获取模型")
			finish()
			screen.Frame()
			assertCatalogStatus(t, screen, e.elapsed)
			if w.modelTask.failed || e.Model != "demo" || !screen.HasText("已获取 1 个模型") {
				t.Fatal(screen.Texts())
			}
			clickControl(t, screen, ui.RoleButton, "保存模型")
			finish()
			screen.Frame()
			assertNoChat(t, screen)
			if len(w.library.items) != 1 || w.checkLatency(w.library.items[0]) != e.elapsed {
				t.Fatal("saved model missing read-only latency")
			}
			if data, err := os.ReadFile(w.library.file); err != nil || strings.Contains(string(data), "demo-value") {
				t.Fatal("could not verify key-free preferences")
			}
			clickControl(t, screen, ui.RoleButton, "编辑模型")
			clickControl(t, screen, ui.RoleTextField, "Base URL")
			screen.Type("2")
			if edit := w.library.edit; edit.elapsed != 0 || edit.key.Value != "" || len(edit.ids) > 0 || calls.Load() != 1 {
				t.Fatal("stale credentials, status, or extra requests after editing base URL")
			}
		})
	}
}

func TestMagpieCatalogLatencyIsReadOnly(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.ContentLength != 0 || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			t.Error("gateway discovery must be read-only and anonymous")
		}
		switch n := calls.Add(1); {
		case n == 1 && r.RequestURI == "/":
			fmt.Fprint(rw, `{"name":"magpie","version":"0.1.1","apis":["/v1/chat/completions"]}`)
		case n == 2 && r.RequestURI == "/v1/models":
			fmt.Fprint(rw, `{"data":[{"id":"demo/model"}]}`)
		default:
			t.Error("unexpected gateway request")
			rw.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	t.Setenv("MAGPIE_ADDR", server.URL)
	w, finish := newSubscriptionWindow(t)
	w.page, w.sourceTab = modelsPage, magpieTab
	w.gateway.key.Value = "clear-on-auto-detect"
	screen := ui.NewTester(w.view, 690, 448)
	clickControl(t, screen, ui.RoleButton, "自动检测")
	finish()
	screen.Frame()
	assertNoChat(t, screen)
	g := &w.gateway
	assertCatalogStatus(t, screen, g.elapsed)
	if g.task.failed || g.model != "demo/model" || g.key.Value != "" || !screen.HasText("1 个模型") {
		t.Fatal(screen.Texts())
	}
	clickControl(t, screen, ui.RoleButton, "设为首选")
	finish()
	screen.Frame()
	if len(w.library.items) != 1 || w.checkLatency(g.preference()) != g.elapsed {
		t.Fatal("missing verified gateway model")
	}
	clickControl(t, screen, ui.RoleTextField, "网关密钥")
	screen.Type("changed")
	if g.elapsed != 0 || len(g.ids) != 0 || g.model != "" || calls.Load() != 2 {
		t.Fatal("stale gateway catalog or unexpected model request")
	}
}
