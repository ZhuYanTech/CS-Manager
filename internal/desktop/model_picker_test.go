package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPickerSubscriptionSwitch(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	screen := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Children(func() { w.modelPickerView(c) })
	}, 470, 360)
	clickControl(t, screen, ui.RoleButton, "前往设置")
	if w.page != modelsPage {
		t.Fatal("empty picker did not link to settings")
	}
	w.page = homePage
	p := modelPrefs{Protocol: chatGPTProtocol, Model: "gpt-test", Effort: "high"}
	w.library.items, w.library.edit = []modelPrefs{p}, nil
	w.applyPreferred()
	w.checkModelOptions()
	screen.Frame()
	if !screen.HasText("正在检测可用模型…") {
		t.Fatal(screen.Texts())
	}
	finish()
	screen.Frame()
	if !w.modelReady() || !screen.HasText(p.Model) {
		t.Fatal(screen.Texts())
	}
	clickControl(t, screen, ui.RolePopUpButton, "首选模型")
	if !screen.HasText("gpt-main") || !screen.HasText("ChatGPT 订阅") {
		t.Fatal(screen.Texts())
	}
	screen.Key(0, ui.KeyEnd)
	screen.Key(0, ui.KeyEnter)
	finish()
	screen.Frame()
	got := loadModels(w.library.file)
	if !w.modelReady() || len(got.items) != 1 || got.items[0].Model != "gpt-main" || got.items[0].Effort != "medium" || w.subscription.preference() != got.items[0] {
		t.Fatalf("picker updated incorrectly: %v", got.items)
	}
	screen.Advance(time.Second)
	if screen.FramePending() {
		t.Fatal("picker did not settle")
	}
}

func TestCompactModelPane(t *testing.T) {
	for _, tab := range []int{libraryTab, magpieTab, chatGPTTab} {
		w, _ := newSubscriptionWindow(t)
		w.page, w.sourceTab = modelsPage, tab
		w.subscription.catalog = subscriptionFixture()
		w.subscription.elapsed = time.Millisecond
		w.subscription.selectModel("gpt-main", "medium")
		w.gateway = gatewaySource{base: "http://localhost:3425/v1", model: "gateway/model", ids: []string{"gateway/model"}, version: "1.0.1", elapsed: time.Millisecond}
		screen := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(managerTheme(c))
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() { w.modelView(c) })
			})
		}, 562, 330)
		checkBounds := func(name string) {
			t.Helper()
			b, ok := screen.AccessByRole(ui.RoleButton, name)
			if !ok || b.Offscreen || b.Bounds.W <= 0 || b.Bounds.X < 0 || b.Bounds.X+b.Bounds.W > 562.1 || b.Bounds.Y+b.Bounds.H > 330 {
				t.Fatalf("clipped control %s, tab=%d, bounds=%v", name, tab, b.Bounds)
			}
		}
		if tab == libraryTab {
			checkBounds("获取模型")
			checkBounds("保存模型")
			w.library.edit = nil
			w.library.items = []modelPrefs{{Protocol: chatGPTProtocol, Model: "gpt-main"}, {Protocol: magpieProtocol, Model: "gateway/model", Base: w.gateway.base}}
			screen.Frame()
			checkBounds("添加模型")
			checkBounds("设为首选")
			checkBounds("查看 Magpie 网关")
		} else {
			checkBounds("设为首选")
			if tab == chatGPTTab {
				checkBounds("测试连接")
			} else {
				checkBounds("自动检测")
			}
		}
	}
}
