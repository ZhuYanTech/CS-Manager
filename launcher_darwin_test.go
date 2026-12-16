package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

func TestLauncherFitsWithoutDisclosure(t *testing.T) {
	running := true
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	for _, size := range [][2]int{{690, 448}, {690, 490}, {690, 540}, {780, 558}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprint(size, dark), func(t *testing.T) {
				w := window{page: homePage, ready: true, escape: p, escapeSaved: p, npmLatest: "9.9.9",
					state:       updateState{Installed: appIdentity{Version: "0.1.76", Official: true}, DetectedPath: "/Applications/Claude Science.app", LocalRunning: &running, Running: true, Latest: "0.1.77"},
					escapeState: workspaceState{Configured: true, Running: true, Model: p.Model}}
				w.modelKey.Mode = localmodel.Bearer
				screen := ui.NewTester(w.view, size[0], size[1])
				screen.SetDark(dark)
				for _, mode := range []string{officialWorkspace, localWorkspace} {
					if err := screen.Click(mode); err != nil {
						t.Fatal(err)
					}
					labels := []string{"检查版本", "选择应用…", "恢复上次安装", "检查管理器更新", "通过 npm 更新", "启动网页端", "启动 APP"}
					if mode == localWorkspace {
						labels = append(labels, "服务地址", "API Key", "默认模型", "获取模型", chatPage)
					} else {
						for _, name := range []string{"API Key", "模型配置", "服务地址", "获取模型", chatPage} {
							if screen.HasText(name) {
								t.Errorf("original mode leaked %q", name)
							}
						}
					}
					for _, label := range labels {
						box, ok := screen.Find(label)
						if !ok || box.W < 8 || box.H < 10 || box.Y < 0 || box.Y+box.H > float32(size[1]) {
							t.Errorf("missing or clipped %s at %v", label, box)
						}
					}
					for _, label := range []string{"更多选项", "更改模型", "设置"} {
						if screen.HasText(label) {
							t.Errorf("unexpected disclosure %s", label)
						}
					}
					for _, a := range screen.AccessAll() {
						if a.Role == ui.RoleButton && (a.Offscreen || a.Bounds.H < 25 || a.Bounds.W < 30) {
							t.Errorf("button %q clipped %+v", a.Name, a.Bounds)
						}
					}
				}
				screen.Advance(time.Second)
				if screen.FramePending() {
					t.Error("launcher should settle")
				}
			})
		}
	}
}

func TestLauncherKeyScope(t *testing.T) {
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "selected"}
	w := window{page: homePage, workspaceMode: localWorkspaceMode, escape: p, escapeSaved: p, escapeCatalogBase: p.Base, escapeModels: []string{p.Model}}
	w.modelKey.Mode = localmodel.Bearer
	screen := ui.NewTester(w.view, 690, 448)
	const secret = "synthetic-private-value"
	if err := screen.Click("API Key"); err != nil {
		t.Fatal(err)
	}
	screen.Type(secret)
	if w.modelKey.Value != secret || w.workspaceMode != localWorkspaceMode || w.hasCatalog() || w.escape.Model != "" {
		t.Fatal("key did not invalidate the previous model")
	}
	masked := false
	for _, a := range screen.AccessAll() {
		if a.Password && a.Name == "API Key" {
			masked = true
		}
		if strings.Contains(a.Value, secret) {
			t.Fatal("key leaked to accessibility")
		}
	}
	if !masked {
		t.Fatal("missing secure input")
	}
	screen.Key(ui.Cmd, ui.KeyA)
	screen.Command("copy")
	if screen.Clipboard() == secret {
		t.Fatal("password was copied")
	}
	w.escapeCatalogBase = w.escape.Base
	w.escapeModels = []string{"new-model"}
	w.escape.Model = "new-model"
	screen.Frame()
	if b, ok := screen.AccessByRole(ui.RoleButton, "启动 APP"); !ok || !b.Disabled {
		t.Fatal("key cannot be silently dropped on launch")
	}
	if err := screen.Click("认证方式"); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click(localmodel.XAPIKey); err != nil {
		t.Fatal(err)
	}
	if w.hasCatalog() || w.escape.Model != "" || w.modelKey.Value != secret || w.modelKey.Mode != localmodel.XAPIKey {
		t.Fatal("auth mode did not invalidate catalog")
	}
	if err := screen.Click("模型服务地址"); err != nil {
		t.Fatal(err)
	}
	screen.Key(ui.Cmd, ui.KeyA)
	screen.Type("https://other.example/v1")
	if w.modelKey.Value != "" {
		t.Fatal("key followed change to another address")
	}
	if err := screen.Click("API Key"); err != nil {
		t.Fatal(err)
	}
	screen.Key(ui.Cmd, ui.KeyZ)
	if w.modelKey.Value != "" {
		t.Fatal("undo restored key after endpoint edit")
	}
	if err := screen.Click("取消更改"); err != nil || w.escape != p {
		t.Fatalf("reset failed: %v", err)
	}
}

func TestDiagnosticFitsAndHasSeparateKey(t *testing.T) {
	w := window{page: homePage, workspaceMode: localWorkspaceMode, prefs: modelPrefs{Base: "http://localhost:3425", Protocol: anthropicProtocol}}
	w.modelKey.Value = "home-only"
	screen := ui.NewTester(w.view, 690, 448)
	if err := screen.Click(chatPage); err != nil {
		t.Fatal(err)
	}
	if w.diagnosticCredentials().Value != "" {
		t.Fatal("home credential shared with diagnostic service")
	}
	if err := screen.Click("API Key"); err != nil {
		t.Fatal(err)
	}
	screen.Type("diagnostic-only")
	if w.diagnosticCredentials().Mode != localmodel.XAPIKey || w.diagnosticCredentials().Value != "diagnostic-only" {
		t.Fatal("diagnostic credentials not bound")
	}
	if err := screen.Click("接口协议"); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click(openAIProtocol); err != nil {
		t.Fatal(err)
	}
	if w.diagnosticCredentials().Mode != localmodel.Bearer || w.diagnosticCredentials().Value != "" {
		t.Fatal("protocol change retained old credential")
	}
	if b, ok := screen.AccessByRole(ui.RoleButton, "发送"); !ok || b.Offscreen || b.Bounds.H < 25 {
		t.Fatal("send control clipped")
	}
	if err := screen.Click("返回启动页"); err != nil {
		t.Fatal(err)
	}
	if w.modelKey.Value != "home-only" {
		t.Fatal("diagnostics replaced launcher credential")
	}
}

func TestSearchLongCatalog(t *testing.T) {
	const base = "http://localhost:3425"
	w := window{page: homePage, workspaceMode: localWorkspaceMode, escape: escapePrefs{Base: base, Model: "model-00"}, escapeCatalogBase: base}
	for i := range 100 {
		w.escapeModels = append(w.escapeModels, fmt.Sprintf("model-%02d", i))
	}
	screen := ui.NewTester(w.view, 690, 448)
	if err := screen.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	screen.Type("99")
	screen.Key(0, ui.KeyEnter)
	if w.escape.Model != "model-99" || w.customLaunchBlock() != "" {
		t.Fatalf("search result was %q", w.escape.Model)
	}
	w.modelKey.Value = "private-fixture"
	w.escapeState.Running = true
	if strings.Contains(w.customLaunchBlock(), "停止") {
		t.Fatal("must not prompt users to stop a running instance for an unsupported launch")
	}
}
