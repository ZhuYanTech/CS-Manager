package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

func TestResponsiveModelSettings(t *testing.T) {
	for _, size := range [][2]int{{620, 410}, {648, 440}, {780, 536}, {1280, 840}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			w, _ := newSubscriptionWindow(t)
			w.page, w.sourceTab = modelsPage, chatGPTTab
			w.subscription.catalog = subscriptionFixture()
			w.subscription.elapsed = time.Millisecond
			w.subscription.selectModel("gpt-main", "medium")
			w.gateway = gatewaySource{base: "http://localhost:3425/v1", model: "gateway/model", ids: []string{"gateway/model"}, version: "1.0.1", elapsed: time.Millisecond}
			w.npmAvailable = true
			screen := ui.NewTester(w.view, size[0], size[1])
			box := func(name string) ui.Rect {
				t.Helper()
				r, ok := screen.Find(name)
				if !ok {
					for _, s := range screen.Texts() {
						if strings.Contains(s, name) {
							r, ok = screen.Find(s)
							break
						}
					}
				}
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+.1 || r.Y+r.H > float32(size[1])+.1 {
					t.Fatalf("unreachable %q %v in %v", name, r, screen.Texts())
				}
				return r
			}
			aboveUpdates := func(button string) {
				t.Helper()
				r := box(button)
				if update := box("系统更新"); r.Y+r.H > update.Y {
					t.Fatalf("%s %v overlaps update %v", button, r, update)
				}
				box("检查更新")
			}
			inRow := func(first, last string) {
				t.Helper()
				l, r := box(first), box(last)
				if l.X+l.W > r.X || l.Y+l.H <= r.Y || r.Y+r.H <= l.Y {
					t.Fatalf("%q %v and %q %v must share one row", first, l, last, r)
				}
			}
			inRow("gpt-main", "中")
			inRow("测速", "设为首选")
			aboveUpdates("设为首选")
			w.sourceTab = magpieTab
			screen.Frame()
			inRow("只查询", "设为首选")
			aboveUpdates("设为首选")
			w.sourceTab = libraryTab
			w.modelTask = activity{failed: true, notice: strings.Repeat("模型配置无法保存", 55)}
			screen.Frame()
			aboveUpdates("保存模型")
		})
	}
}

func TestSavedModelPages(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	w.page, w.library.edit = modelsPage, nil
	for i := range 19 {
		w.library.items = append(w.library.items, modelPrefs{Protocol: localmodel.OpenAI, Model: fmt.Sprintf("saved-%02d", i), Base: "https://example.org/v1"})
	}
	screen := ui.NewTester(w.view, 620, 410)
	for range len(w.library.items) {
		b, ok := screen.AccessByRole(ui.RoleButton, "下一页")
		if !ok {
			t.Fatal("missing model navigation")
		}
		if b.Disabled {
			break
		}
		clickControl(t, screen, ui.RoleButton, "下一页")
	}
	if !screen.HasText("saved-18") {
		t.Fatal("missing last model", screen.Texts())
	}
	clickControl(t, screen, ui.RoleButton, "上一页")
	if screen.HasText("saved-18") {
		t.Fatal("previous page unchanged")
	}

	// Returning to the library after pinning a model must reveal index zero.
	w.subscription.catalog = subscriptionFixture()
	w.subscription.selectModel("gpt-main", "medium")
	w.sourceTab = chatGPTTab
	screen.Frame()
	clickControl(t, screen, ui.RoleButton, "设为首选")
	finish()
	w.sourceTab = libraryTab
	screen.Frame()
	if !screen.HasText("gpt-main") || !screen.HasText("首选") {
		t.Fatal(screen.Texts())
	}

	clickControl(t, screen, ui.RoleButton, "添加模型")
	w.library.edit.Base = "https://example.org/v1"
	w.library.edit.Model = "added-last"
	screen.Frame()
	clickControl(t, screen, ui.RoleButton, "保存模型")
	finish()
	screen.Frame()
	if !screen.HasText("added-last") {
		t.Fatal("saved item not shown", screen.Texts())
	}
	large := ui.NewTester(w.view, 800, 600)
	if !large.HasText("added-last") {
		t.Fatal("resize lost selected page", large.Texts())
	}
}
