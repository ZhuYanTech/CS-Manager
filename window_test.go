package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Cretu/CS-Manager/internal/localmodel"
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
	if err := s.Click(modelsPage); err != nil {
		t.Fatal(err)
	}
	if !s.HasText("获取模型") || s.HasText("发送") || s.HasText("正在检查版本…") {
		t.Fatal(s.Texts())
	}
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
	clickControl(t, s, ui.RoleTextField, "本机地址")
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
	for _, bad := range []modelPrefs{{"localhost:3425/v1/", "demo", localmodel.Anthropic}, {"https://example.com", "m", localmodel.OpenAI}, {want.Base, "bad id", localmodel.OpenAI}} {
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
	if menu.ItemByID("copy") != nil || menu.ItemByID("launch") != nil || menu.ItemByID("quit").Role != mygo.RoleQuit {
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
	if menu.ItemByID("copy") == nil || (runtime.GOOS == "darwin" && menu.ItemByID("launch") == nil) {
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
