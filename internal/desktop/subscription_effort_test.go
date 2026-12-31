package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCompactSubscriptionEffort(t *testing.T) {
	w, _ := newSubscriptionWindow(t)
	w.page, w.sourceTab = modelsPage, chatGPTTab
	s := w.subscription
	s.catalog, s.elapsed = subscriptionFixture(), time.Millisecond
	s.catalog.Models[1].DefaultEffort = ""
	s.selectModel("gpt-main", "")
	screen := ui.NewTester(w.view, 620, 410)
	trigger, ok := screen.AccessByRole(ui.RolePopUpButton, "推理强度")
	label, found := screen.Find("默认值")
	r := trigger.Bounds
	if !ok || !found || label.W <= 0 || label.X < r.X || label.X+label.W > r.X+r.W-14 || r.W > label.W+36 {
		t.Fatalf("effort selector %v should fit three characters %v and a chevron", r, label)
	}
	clickControl(t, screen, ui.RolePopUpButton, "推理强度")
	screen.Key(0, ui.KeyEnd)
	screen.Key(0, ui.KeyEnter)
	if s.preference().Effort != "high" || !screen.HasText("高") {
		t.Fatalf("effort selection failed: %q, %v", s.effort, screen.Texts())
	}
	clickControl(t, screen, ui.RolePopUpButton, "推理强度")
	screen.Key(0, ui.KeyHome)
	screen.Key(0, ui.KeyEnter)
	if s.preference().Effort != "" || !screen.HasText("默认值") {
		t.Fatalf("default effort not restored: %q, %v", s.effort, screen.Texts())
	}
}
