package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLaunchMenuRoutesBothModes(t *testing.T) {
	w := window{state: updateState{Installed: pinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
	w.state.DesktopRunning = true
	w.otherRunning = "/Applications/Another.app"
	shown := 0
	menu := w.trayMenu(func() { shown++ })
	for i, tc := range []struct {
		id   string
		mode int
		want string
	}{
		{"launch", officialWorkspaceMode, "APP"}, {"custom-web", localWorkspaceMode, "请填写模型服务地址"},
		{"web", officialWorkspaceMode, "其他版本正在运行"}, {"custom-launch", localWorkspaceMode, "请填写模型服务地址"},
	} {
		entry := menu.ItemByID(tc.id)
		if entry == nil || entry.Click == nil {
			t.Fatalf("missing tray action %s", tc.id)
		}
		// Each entry should resolve its own launch checks without starting a real app.
		w.page, w.workspaceMode, w.toast = modelsPage, 1-tc.mode, ""
		entry.Click(nil, nil)
		if shown != i+1 || w.page != homePage || w.workspaceMode != tc.mode || w.homeTask.busy() {
			t.Fatalf("misrouted %s", tc.id)
		}
		if !strings.Contains(w.toast+w.homeTask.notice, tc.want) {
			t.Errorf("%s: %q %q", tc.id, w.toast, w.homeTask.notice)
		}
	}
}

func TestUseSavedModelForCustomLaunch(t *testing.T) {
	updates := make(chan func(), 1)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/v1/models?limit=100" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			t.Error("expected an anonymous workspace catalog request only")
		}
		fmt.Fprint(rw, `{"data":[{"id":"first"},{"id":"chosen"}]}`)
	}))
	defer server.Close()
	const path = "/Applications/Claude Science.app"
	w := window{page: modelsPage, path: path, ready: true, post: func(f func()) { updates <- f },
		state: updateState{Installed: pinnedSource(), DetectedPath: path}}
	w.modelKey.Value = "old-endpoint-only"
	w.library.items = []modelPrefs{{Base: server.URL + "/v1", Model: "chosen", Protocol: localmodel.Anthropic}}
	s := ui.NewTester(w.view, 690, 448)
	clickControl(t, s, ui.RoleButton, "用于自定义启动")
	select {
	case update := <-updates:
		update()
	case <-time.After(3 * time.Second):
		t.Fatal("no workspace catalog response")
	}
	s.Frame()
	if w.page != homePage || w.workspaceMode != localWorkspaceMode || w.draft.Model != "chosen" || w.draft.Base != server.URL || w.modelKey.Value != "" || w.launchBlock() != "" {
		t.Fatalf("model not selected: %v %q", w.draft, w.homeTask.notice)
	}
	for _, label := range []string{"启动 APP", "启动网页端"} {
		if b, ok := s.AccessByRole(ui.RoleButton, label); !ok || b.Offscreen || b.Disabled {
			t.Errorf("expected enabled %s after choosing a profile", label)
		}
	}
	w.workspaces = map[string]*mygo.Window{localWorkspace: new(mygo.Window)}
	s.Frame()
	if b, ok := s.AccessByRole(ui.RoleButton, "打开网页端"); !ok || b.Disabled {
		t.Fatal("the desktop window should not block the web entry")
	}
}

func TestLauncherFitsWithoutDisclosure(t *testing.T) {
	running := true
	p := workspacePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	for _, size := range [][2]int{{690, 448}, {690, 490}, {690, 540}, {780, 558}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprint(size, dark), func(t *testing.T) {
				w := window{page: homePage, ready: true, draft: p, saved: p, npmLatest: "9.9.9",
					state:     updateState{Installed: appIdentity{Version: "0.1.76", Official: true}, DetectedPath: "/Applications/Claude Science.app", LocalRunning: &running, Running: true, Latest: "0.1.77"},
					workspace: workspaceState{Configured: true, Running: true, Model: p.Model}}
				w.modelKey.Mode = localmodel.Bearer
				screen := ui.NewTester(w.view, size[0], size[1])
				screen.SetDark(dark)
				for _, mode := range []string{officialWorkspace, localWorkspace} {
					if err := screen.Click(mode); err != nil {
						t.Fatal(err)
					}
					labels := []string{"检查版本", "选择应用…", "检查管理器更新", modelsPage, "打开网页端", "启动 APP"}
					if mode == localWorkspace {
						labels = append(labels, "服务地址", "API Key", "默认模型", "获取模型", "停止后台")
					} else {
						for _, name := range []string{"API Key", "模型配置", "服务地址", "获取模型"} {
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
					for _, label := range []string{"更多选项", "更改模型", "设置", "恢复上次安装", "本机连接诊断"} {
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

func TestLaunchProgressLifecycle(t *testing.T) {
	for _, mode := range []int{officialWorkspaceMode, localWorkspaceMode} {
		for _, web := range []bool{false, true} {
			updates := make(chan func(), 2)
			w := window{page: homePage, ready: true, workspaceMode: mode, post: func(f func()) { updates <- f },
				state: updateState{Installed: pinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
			s := ui.NewTester(w.view, 690, 448)
			s.SetDark(web)
			w.launchJob(web, 2, "校验应用和工作区", func(report launchReport) (func(), error) {
				report(2, "等待本机服务就绪")
				return nil, fmt.Errorf("测试失败提示")
			})
			w.launch.started = s.Now()
			s.Frame()
			if !s.HasText("启动中") || !s.HasText("第 1/2 步") || !w.blocksClose() {
				t.Fatal("first launch stage missing")
			}
			next := func() func() {
				t.Helper()
				select {
				case f := <-updates:
					return f
				case <-time.After(time.Second):
					t.Fatal("no progress callback")
					return nil
				}
			}
			stage := next()
			stage()
			s.Frame()
			s.Advance(2100 * time.Millisecond)
			title := "正在启动 APP"
			if web {
				title = "正在打开网页端"
			}
			for _, label := range []string{title, "等待本机服务就绪", "第 2/2 步", "已用 2 秒"} {
				box, ok := s.Find(label)
				if !ok || box.Y < 360 || box.Y+box.H > 448 || box.X < 0 || box.X+box.W > 690 {
					t.Fatalf("missing or clipped %s: %v", label, box)
				}
			}
			if bar, ok := s.AccessByRole(ui.RoleProgress, "等待本机服务就绪"); !ok || bar.Offscreen || bar.Bounds.W < 250 {
				t.Fatalf("launch progress not visible: %+v", bar)
			}
			next()()
			stage() // A late worker update must not resurrect a dismissed panel.
			s.Frame()
			s.Advance(2 * time.Second)
			if w.launch != nil || w.homeTask.busy() || !s.HasText("测试失败提示") || s.FramePending() || !s.HasText("启动网页端") {
				t.Fatal("launch did not settle after a failure")
			}
		}
	}
}

func TestLauncherKeyScope(t *testing.T) {
	p := workspacePrefs{Base: "http://127.0.0.1:3425", Model: "selected"}
	w := window{page: homePage, workspaceMode: localWorkspaceMode, draft: p, saved: p, catalogBase: p.Base, catalogModels: []string{p.Model}}
	w.modelKey.Mode = localmodel.Bearer
	screen := ui.NewTester(w.view, 690, 448)
	const secret = "synthetic-private-value"
	if err := screen.Click("API Key"); err != nil {
		t.Fatal(err)
	}
	screen.Type(secret)
	if w.modelKey.Value != secret || w.workspaceMode != localWorkspaceMode || w.hasCatalog() || w.draft.Model != "" {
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
	w.catalogBase = w.draft.Base
	w.catalogModels = []string{"new-model"}
	w.draft.Model = "new-model"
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
	if w.hasCatalog() || w.draft.Model != "" || w.modelKey.Value != secret || w.modelKey.Mode != localmodel.XAPIKey {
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
	if err := screen.Click("取消更改"); err != nil || w.draft != p {
		t.Fatalf("reset failed: %v", err)
	}
}

func TestModelLibraryHasSeparateKeyAndNoChat(t *testing.T) {
	w := window{page: homePage, workspaceMode: localWorkspaceMode}
	w.library.begin(-1)
	w.modelKey.Value = "home-only"
	screen := ui.NewTester(w.view, 690, 448)
	if err := screen.Click(modelsPage); err != nil {
		t.Fatal(err)
	}
	if w.library.edit.key.Value != "" {
		t.Fatal("home credential shared with model library")
	}
	clickControl(t, screen, ui.RoleTextField, "API Key")
	screen.Type("catalog-only")
	if w.library.edit.key.Value != "catalog-only" {
		t.Fatal("catalog credentials not bound")
	}
	if err := screen.Click(localmodel.Anthropic); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click(localmodel.OpenAI); err != nil {
		t.Fatal(err)
	}
	if w.library.edit.Protocol != localmodel.OpenAI || w.library.edit.key.Value != "" {
		t.Fatal("protocol change retained old credential")
	}
	if b, ok := screen.AccessByRole(ui.RoleButton, "保存模型"); !ok || b.Offscreen || b.Bounds.H < 25 || screen.HasText("发送") {
		t.Fatal("missing save or unexpected chat controls")
	}
	if err := screen.Click(homePage); err != nil {
		t.Fatal(err)
	}
	if w.modelKey.Value != "home-only" || !screen.HasText("服务地址") {
		t.Fatal("model library replaced launcher state")
	}
}

func TestSearchLongCatalog(t *testing.T) {
	const base = "http://localhost:3425"
	w := window{page: homePage, workspaceMode: localWorkspaceMode, draft: workspacePrefs{Base: base, Model: "model-00"}, catalogBase: base}
	for i := range 100 {
		w.catalogModels = append(w.catalogModels, fmt.Sprintf("model-%02d", i))
	}
	screen := ui.NewTester(w.view, 690, 448)
	if err := screen.Click("选择模型"); err != nil {
		t.Fatal(err)
	}
	screen.Type("99")
	screen.Key(0, ui.KeyEnter)
	if w.draft.Model != "model-99" || w.customLaunchBlock() != "" {
		t.Fatalf("search result was %q", w.draft.Model)
	}
	w.modelKey.Value = "private-fixture"
	w.workspace.Running = true
	if strings.Contains(w.customLaunchBlock(), "停止") {
		t.Fatal("must not prompt users to stop a running instance for an unsupported launch")
	}
}
