package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLaunchMenuRoutesBothModes(t *testing.T) {
	w := window{state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
	w.state.DesktopRunning = true
	w.otherRunning = "/Applications/Another.app"
	shown := 0
	menu := w.trayMenu(func() { shown++ })
	for i, tc := range []struct {
		id   string
		mode int
		want string
	}{
		{"launch", officialWorkspaceMode, "APP"}, {"custom-web", localWorkspaceMode, "请在设置中选择模型"},
		{"web", officialWorkspaceMode, "其他版本正在运行"}, {"custom-launch", localWorkspaceMode, "请在设置中选择模型"},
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

func openSettingsPane(t *testing.T, screen *ui.Tester, name string) {
	t.Helper()
	clickControl(t, screen, ui.RoleRadio, "系统配置")
	if name != modelsPage {
		if err := screen.Click(name); err != nil {
			t.Fatal(err, screen.Texts())
		}
	}
	assertNoChat(t, screen)
}

func TestLauncherOpensSettingsWithoutScience(t *testing.T) {
	w := window{page: homePage, ready: true, npmAvailable: true}
	p := modelPrefs{Base: "https://example.org/v1", Model: "saved", Protocol: localmodel.Responses}
	w.library.items = []modelPrefs{p}
	s := ui.NewTester(w.view, 690, 448)
	assertNoChat(t, s)
	if !s.HasText("原生模式") || !s.HasText("自定义模式") {
		t.Fatal("missing mode selectors", s.Texts())
	}
	openSettingsPane(t, s, modelsPage)
	if w.page != modelsPage || !s.HasText(p.Model) {
		t.Fatal("settings should show model configuration", s.Texts())
	}
	for _, tab := range []string{"原生模式", "自定义模式", "系统配置", "模型配置", "系统更新"} {
		if !s.HasText(tab) {
			t.Errorf("missing %s in %v", tab, s.Texts())
		}
	}
	if s.HasText("安装管理") || s.HasText("本机服务") || s.HasText("返回首页") {
		t.Error("obsolete pages")
	}
	clickControl(t, s, ui.RoleRadio, "原生模式")
	if w.page != homePage || w.homeTask.busy() || len(w.library.items) != 1 || w.library.items[0] != p {
		t.Fatal("navigation lost state or launched a service")
	}
}

func TestStandaloneNoticeWithoutClaudeEntry(t *testing.T) {
	w := window{page: homePage, ready: true, state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
	s := ui.NewTester(w.view, 620, 410)
	if !s.HasText("Claude Science 0.1.76 是最后一个独立版本") {
		t.Fatal(s.Texts())
	}
	if _, ok := s.AccessByRole(ui.RoleButton, "启动 Claude"); ok {
		t.Fatal("unrelated desktop launcher still present")
	}
}

func TestLauncherResizeKeepsActionsAndHint(t *testing.T) {
	for _, dark := range []bool{false, true} {
		w := window{ready: true, state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
		s := ui.NewTester(w.view, 620, 410)
		s.SetDark(dark)
		s.SetPreferences(ui.Preferences{ReduceMotion: true})
		button := func(name string) ui.Rect {
			t.Helper()
			b, ok := s.AccessByRole(ui.RoleButton, name)
			if !ok || b.Offscreen {
				t.Fatalf("missing %s: %+v", name, b)
			}
			return b.Bounds
		}
		if _, ok := s.AccessByRole(ui.RoleButton, "设置"); ok {
			t.Fatal("standalone gear should not be shown")
		}
		for _, size := range [][2]int{{620, 410}, {1024, 768}, {648, 440}, {620, 410}} {
			s.SetSize(size[0], size[1])
			var baseline float32
			for i, hint := range []string{"Claude Science " + science.Version + " 是最后一个独立版本", "在设置中添加模型，或检查现有连接"} {
				w.workspaceMode = i
				w.toast, w.npmStatus, w.showUpdateStatus = "已保存设置", "已是最新版本", true
				w.updateDeadline = time.Time{}
				s.Frame()
				r, ok := s.Find(hint)
				if !ok || r.Y+r.H > float32(size[1]) || float32(size[1])-r.Y > 48 || i == 1 && r.Y != baseline {
					t.Fatalf("%v mode %d: misaligned footer %v, baseline %v", size, i, r, baseline)
				}
				baseline = r.Y
				app, web := button("启动 APP"), button("启动网页端")
				if app.W != web.W || app.H != web.H || app.Y != web.Y || app.X+app.W >= web.X || web.X+web.W > float32(size[0]) {
					t.Fatalf("%v mode %d: launch targets %v, %v", size, i, app, web)
				}
				if i == 0 {
					img := s.Image()
					colorAt := func(r ui.Rect) [3]uint8 {
						p := img.RGBAAt(int(r.X+8), int(r.Y+r.H/2))
						return [3]uint8{p.R, p.G, p.B}
					}
					if colorAt(app) != colorAt(web) {
						t.Fatal("launch actions have different emphasis")
					}
				}
				for _, label := range []string{"已保存设置", w.npmStatus} {
					if feedback, ok := s.Find(label); !ok || feedback.Y+feedback.H > r.Y || feedback.Y < app.Y+app.H {
						t.Fatalf("%s at %v overlaps button %v or hint %v", label, feedback, app, r)
					}
				}
				s.Advance(5 * time.Second)
				if after, _ := s.Find(hint); after != r || s.HasText("已保存设置") || s.HasText(w.npmStatus) {
					t.Fatal("transient status moved the mode hint", s.Texts())
				}
			}
		}
	}
}

func TestUseSavedModelForCustomLaunch(t *testing.T) {
	updates := make(chan func(), 1)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/v1/models" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
			t.Error("expected an anonymous provider catalog request only")
		}
		fmt.Fprint(rw, `{"data":[{"id":"first"},{"id":"chosen"}]}`)
	}))
	defer server.Close()
	const path = "/Applications/Claude Science.app"
	w := window{page: modelsPage, path: path, ready: true, post: func(f func()) { updates <- f },
		state: science.State{Installed: science.PinnedSource(), DetectedPath: path}}
	w.modelKey.Value = "old-endpoint-only"
	w.library.items = []modelPrefs{{Base: server.URL + "/v1", Model: "chosen", Protocol: localmodel.Anthropic}}
	s := ui.NewTester(w.view, 690, 448)
	clickControl(t, s, ui.RoleButton, "用于自定义模式")
	select {
	case update := <-updates:
		update()
	case <-time.After(3 * time.Second):
		t.Fatal("no workspace catalog response")
	}
	s.Frame()
	if w.page != homePage || w.workspaceMode != localWorkspaceMode || w.draft.Model != "chosen" || w.catalogElapsed <= 0 || w.draft.Base != server.URL || w.modelKey.Value != "" || w.launchBlock() != "" || len(w.modelGroups()) != 1 || len(w.modelGroups()[0].options) != 2 {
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
	p := macworkspace.Prefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	for _, size := range [][2]int{{690, 448}, {690, 490}, {690, 540}, {780, 558}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprint(size, dark), func(t *testing.T) {
				w := window{page: homePage, ready: true, draft: p, saved: p, npmLatest: "9.9.9",
					state:     science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app", LocalRunning: &running, Running: true, Latest: "0.1.77"},
					workspace: macworkspace.State{Configured: true, Running: true, Model: p.Model}}
				w.modelKey.Mode = localmodel.Bearer
				screen := ui.NewTester(w.view, size[0], size[1])
				screen.SetDark(dark)
				for _, mode := range []string{officialWorkspace, localWorkspace} {
					if err := screen.Click(mode); err != nil {
						t.Fatal(err)
					}
					assertNoChat(t, screen)
					labels := []string{"原生模式", "自定义模式", "打开网页端", "启动 APP"}
					if mode == localWorkspace {
						labels = append(labels, "停止后台")
					}
					if b, ok := screen.AccessByRole(ui.RoleRadio, "系统配置"); !ok || b.Disabled || b.Offscreen {
						t.Errorf("missing settings: %+v", b)
					}
					for _, label := range labels {
						box, ok := screen.Find(label)
						if !ok || box.W < 8 || box.H < 10 || box.X < 0 || box.X+box.W > float32(size[0]) || box.Y < 0 || box.Y+box.H > float32(size[1]) {
							t.Errorf("missing or clipped %s at %v", label, box)
						}
					}
					for _, label := range []string{"检查版本", "选择应用…", "API Key", "Base URL", "获取模型", "恢复上次安装", "本机连接诊断"} {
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

func TestLauncherStopActions(t *testing.T) {
	for mode, stop := range []string{"停止本地实例", "停止后台"} {
		t.Run(stop, func(t *testing.T) {
			running := true
			p := macworkspace.Prefs{Base: "http://127.0.0.1:3425", Model: "local-model"}
			w := window{page: homePage, ready: true, workspaceMode: mode, saved: p, draft: p,
				state:     science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app", LocalRunning: &running},
				workspace: macworkspace.State{Running: true, Configured: true, Model: p.Model}}
			s := ui.NewTester(w.view, 690, 448)
			for _, label := range []string{stop, "启动 APP", "打开网页端"} {
				button, ok := s.AccessByRole(ui.RoleButton, label)
				if !ok || button.Disabled || button.Offscreen || button.Bounds.W != 136 || button.Bounds.H != 38 {
					t.Fatalf("unexpected %s button: %+v", label, button)
				}
			}
			b, _ := s.AccessByRole(ui.RoleButton, stop)
			x, y := b.Bounds.X+8, b.Bounds.Y+b.Bounds.H/2
			resting := s.Image().RGBAAt(int(x), int(y))
			s.Move(x, y)
			s.Advance(250 * time.Millisecond)
			if hovered := s.Image().RGBAAt(int(x), int(y)); hovered == resting {
				t.Fatal("hover should change the stop button background")
			}
			clickControl(t, s, ui.RoleButton, stop)
			if !s.HasText(stop + "？") {
				t.Fatal("stop confirmation must identify the service")
			}
			if mode == localWorkspaceMode {
				if !s.HasText("仅空闲后台可以停止") || !s.HasText("有任务运行时会拒绝操作") {
					t.Fatal("custom stop must explain idle-only shutdown")
				}
			} else if !s.HasText("中断正在运行的任务") {
				t.Fatal("official stop must warn about interrupted tasks")
			}
			clickControl(t, s, ui.RoleButton, "取消")
			if w.confirm != "" || !w.backendRunning() || w.homeTask.busy() {
				t.Fatal("cancel should keep the backend running")
			}
			w.homeTask.operation = reading
			s.Frame()
			for _, label := range []string{stop, "启动 APP", "打开网页端"} {
				if b, ok := s.AccessByRole(ui.RoleButton, label); !ok || !b.Disabled {
					t.Fatalf("%s should be disabled while busy", label)
				}
			}
		})
	}
}

func TestLauncherFeedbackSettles(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduceMotion=%t", reduced), func(t *testing.T) {
			p := macworkspace.Prefs{Base: "http://127.0.0.1:3425", Model: "local-model"}
			w := window{page: homePage, ready: true, draft: p, saved: p,
				state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
			s := ui.NewTester(w.view, 690, 448)
			s.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			if err := s.Click(localWorkspace); err != nil {
				t.Fatal(err)
			}
			if !s.HasText(p.Model) || w.launchBlock() != "" {
				t.Fatal("missing first-launch guidance")
			}
			settle := func() {
				t.Helper()
				s.Advance(time.Second)
				if s.FramePending() {
					t.Fatal("launcher still requesting frames")
				}
			}
			entering, ok := s.Find(p.Model)
			settle()
			settled, shown := s.Find(p.Model)
			if !ok || !shown || reduced && entering != settled {
				t.Fatalf("unexpected mode panel motion: %v -> %v", entering, settled)
			}
			w.workspace = macworkspace.State{Running: true, Configured: true, Model: p.Model}
			s.Frame()
			if !s.HasText("后台运行中") || !s.HasText(p.Model) {
				t.Fatal("missing live workspace guidance")
			}
			settle()
			w.homeTask.notice = "操作已完成"
			s.Frame()
			if !s.HasText(w.homeTask.notice) || !reduced && !s.FramePending() {
				t.Fatal("expected the footer message to change")
			}
			settle()
			if err := s.Click(officialWorkspace); err != nil {
				t.Fatal(err)
			}
			if _, ok := s.AccessByRole(ui.RoleButton, "停止后台"); ok {
				t.Fatal("outgoing panel still accepts actions")
			}
			settle()
		})
	}
}

// Exercise compatibility with local connections saved before the settings merge.
func legacyConnectionTester(w *window) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Children(func() { w.localConnectionFields(c, spacing(c)) })
	}, 610, 420)
}

func TestLauncherKeyboardCatalogAndStableActions(t *testing.T) {
	requests := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.RequestURI()
		fmt.Fprint(rw, `{"data":[{"id":"local-model"}]}`)
	}))
	defer server.Close()
	updates := make(chan func(), 1)
	w := window{page: homePage, ready: true, post: func(f func()) { updates <- f },
		state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
	screen := ui.NewTester(w.view, 690, 448)
	app, _ := screen.Find("启动 APP")
	web, _ := screen.Find("启动网页端")
	if err := screen.Click(localWorkspace); err != nil {
		t.Fatal(err)
	}
	screen = legacyConnectionTester(&w)
	clickControl(t, screen, ui.RoleTextField, "Base URL")
	screen.Type(server.URL)
	screen.Key(0, ui.KeyEnter)
	select {
	case update := <-updates:
		update()
	case <-time.After(3 * time.Second):
		t.Fatal("Enter did not fetch the catalog")
	}
	screen.Frame()
	if len(requests) != 1 || <-requests != "GET /v1/models?limit=100" || w.draft.Model != "local-model" || w.catalogElapsed <= 0 {
		t.Fatal("expected one catalog request and its selected model")
	}
	screen = ui.NewTester(w.view, 690, 448)
	for _, mode := range []string{officialWorkspace, localWorkspace} {
		if err := screen.Click(mode); err != nil {
			t.Fatal(err)
		}
		for label, before := range map[string]ui.Rect{"启动 APP": app, "启动网页端": web} {
			after, ok := screen.Find(label)
			if !ok || after.W != before.W || after.H != before.H || after.Y+after.H > 448 || after.X < 0 || after.X+after.W > 690 {
				t.Fatalf("%s clipped or resized from %v to %v", label, before, after)
			}
		}
	}
	if w.draft.Base != server.URL || w.draft.Model != "local-model" || !w.hasCatalog() {
		t.Fatal("mode switch discarded the catalog")
	}
}

func TestLaunchProgressLifecycle(t *testing.T) {
	for _, mode := range []int{officialWorkspaceMode, localWorkspaceMode} {
		for _, web := range []bool{false, true} {
			updates := make(chan func(), 2)
			w := window{page: homePage, ready: true, workspaceMode: mode, post: func(f func()) { updates <- f },
				state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"}}
			s := ui.NewTester(w.view, 690, 448)
			s.SetDark(web)
			w.launchJob(web, 2, "校验应用和工作区", func(report launchReport) (func(), error) {
				report(2, "等待本机服务就绪")
				return nil, fmt.Errorf("测试失败提示")
			})
			w.launch.started = s.Now()
			s.Frame()
			if !s.HasText("校验应用和工作区") || !s.HasText("第 1/2 步") || !w.blocksClose() {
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
				if !ok || box.Y < 55 || box.Y+box.H > 448 || box.X < 0 || box.X+box.W > 690 {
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
	p := macworkspace.Prefs{Base: "http://127.0.0.1:3425", Model: "selected"}
	w := window{page: homePage, ready: true, state: science.State{Installed: science.PinnedSource(), DetectedPath: "/Applications/Claude Science.app"},
		workspaceMode: localWorkspaceMode, draft: p, saved: p, catalogBase: p.Base, catalogModels: []string{p.Model}}
	w.modelKey.Mode = localmodel.Bearer
	w.catalogElapsed = 5 * time.Millisecond
	screen := legacyConnectionTester(&w)
	const secret = "synthetic-private-value"
	if err := screen.Click("API Key"); err != nil {
		t.Fatal(err)
	}
	screen.Type(secret)
	if w.modelKey.Value != secret || w.workspaceMode != localWorkspaceMode || w.hasCatalog() || w.draft.Model != "" || w.catalogElapsed != 0 {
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
	screen = ui.NewTester(w.view, 690, 448)
	if b, ok := screen.AccessByRole(ui.RoleButton, "启动 APP"); !ok || b.Disabled || w.customRoute().key.Value != secret || w.customRoute().key.Mode != localmodel.Bearer {
		t.Fatal("a verified keyed catalog must retain its credentials on launch")
	}
	screen = legacyConnectionTester(&w)
	if err := screen.Click("认证方式"); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click(localmodel.XAPIKey); err != nil {
		t.Fatal(err)
	}
	if w.hasCatalog() || w.draft.Model != "" || w.modelKey.Value != secret || w.modelKey.Mode != localmodel.XAPIKey {
		t.Fatal("auth mode did not invalidate catalog")
	}
	clickControl(t, screen, ui.RoleTextField, "Base URL")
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
	screen := ui.NewTester(w.view, 690, 650)
	openSettingsPane(t, screen, modelsPage)
	if w.library.edit.key.Value != "" {
		t.Fatal("home credential shared with model library")
	}
	clickControl(t, screen, ui.RoleTextField, "API Key")
	screen.Type("catalog-only")
	if w.library.edit.key.Value != "catalog-only" {
		t.Fatal("catalog credentials not bound")
	}
	if err := screen.Click(localmodel.OpenAI); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click(localmodel.Anthropic); err != nil {
		t.Fatal(err)
	}
	if w.library.edit.Protocol != localmodel.Anthropic || w.library.edit.key.Value != "" {
		t.Fatal("protocol change retained old credential")
	}
	if b, ok := screen.AccessByRole(ui.RoleButton, "保存模型"); !ok || b.Offscreen || b.Bounds.H < 25 || screen.HasText("发送") {
		t.Fatal("missing save or unexpected chat controls")
	}
	if screen.HasText("本机服务") || screen.HasText("安装管理") || !screen.HasText("系统配置") {
		t.Fatal("obsolete settings navigation", screen.Texts())
	}
	if w.modelKey.Value != "home-only" || !screen.HasText("Base URL") {
		t.Fatal("model library replaced launcher state")
	}
}

func TestSearchLongCatalog(t *testing.T) {
	const base = "http://localhost:3425"
	w := window{page: homePage, workspaceMode: localWorkspaceMode, draft: macworkspace.Prefs{Base: base, Model: "model-00"}, catalogBase: base}
	for i := range 100 {
		w.catalogModels = append(w.catalogModels, fmt.Sprintf("model-%02d", i))
	}
	screen := legacyConnectionTester(&w)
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
	if !strings.Contains(w.customLaunchBlock(), "停止") {
		t.Fatal("running projects must never silently switch credentials")
	}
}
