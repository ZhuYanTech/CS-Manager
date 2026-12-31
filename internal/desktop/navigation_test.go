package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNavigationSwitchAndRetarget(t *testing.T) {
	w, _ := newSubscriptionWindow(t)
	w.post = nil
	s := ui.NewTester(w.view, 620, 410)
	nav, _ := s.AccessByRole(ui.RoleRadioGroup, "页面导航")
	look, _ := s.AccessByRole(ui.RoleRadioGroup, "外观")
	if nav.Bounds.H != look.Bounds.H || nav.Bounds.Y != look.Bounds.Y ||
		s.Image().RGBAAt(int(nav.Bounds.X+12), int(nav.Bounds.Y+1)) != s.Image().RGBAAt(int(look.Bounds.X+12), int(look.Bounds.Y+1)) {
		t.Fatalf("appearance and navigation must use the same track: %v vs %v", nav.Bounds, look.Bounds)
	}
	selectTab := func(label string) {
		t.Helper()
		clickControl(t, s, ui.RoleRadio, label)
		s.Move(0, 0)
		for _, name := range []string{"原生模式", "自定义模式", "系统配置"} {
			b, ok := s.AccessByRole(ui.RoleRadio, name)
			if !ok || b.Checked != (label == name) || b.Bounds.Y != nav.Bounds.Y+3 {
				t.Fatalf("after selecting %s: %s checked=%t bounds=%v", label, name, b.Checked, b.Bounds)
			}
		}
	}
	// Sample the clear inset above the labels. Compare tabs in the same
	// frame because the track and surface colors change with the page.
	brightness := func(label string) int {
		b, _ := s.AccessByRole(ui.RoleRadio, label)
		p := s.Image().RGBAAt(int(b.Bounds.X+b.Bounds.W/2), int(b.Bounds.Y+3))
		return (int(p.R) + int(p.G) + int(p.B)) / 3
	}
	assertHighlight := func(label, other1, other2 string) {
		t.Helper()
		got, left, right := brightness(label), brightness(other1), brightness(other2)
		if got <= max(left, right)+8 {
			t.Fatalf("expected highlight on %s: %d vs %s=%d, %s=%d", label, got, other1, left, other2, right)
		}
	}
	assertHighlight("原生模式", "自定义模式", "系统配置")
	selectTab("系统配置")
	if w.workspaceMode != officialWorkspaceMode || !s.HasText("模型配置") || s.HasText("跟随系统") {
		t.Fatal("settings must leave launch state intact and hide appearance")
	}
	s.Advance(125 * time.Millisecond)
	assertHighlight("自定义模式", "原生模式", "系统配置")
	selectTab("原生模式")
	s.Advance(50 * time.Millisecond)
	selectTab("自定义模式")
	s.Advance(40 * time.Millisecond)
	selectTab("系统配置")
	s.Advance(time.Second)
	if w.workspaceMode != localWorkspaceMode || w.page != modelsPage || s.FramePending() {
		t.Fatalf("navigation did not settle on settings with the custom mode preserved: %v", s.Texts())
	}
	assertHighlight("系统配置", "原生模式", "自定义模式")
	s.SetPreferences(ui.Preferences{ReduceMotion: true})
	selectTab("原生模式")
	assertHighlight("原生模式", "自定义模式", "系统配置")
}

func TestNavigationDuringJobs(t *testing.T) {
	w, _ := newSubscriptionWindow(t)
	w.homeTask = activity{operation: reading}
	s := ui.NewTester(w.view, 620, 410)
	checkDisabled := func(label string, disabled bool) {
		t.Helper()
		b, ok := s.AccessByRole(ui.RoleRadio, label)
		if !ok || b.Disabled != disabled {
			t.Fatalf("%s disabled=%v, expected %v", label, b.Disabled, disabled)
		}
	}
	checkDisabled("自定义模式", true)
	checkDisabled("系统配置", false)
	clickControl(t, s, ui.RoleRadio, "系统配置")
	checkDisabled("原生模式", false)
	clickControl(t, s, ui.RoleRadio, "原生模式")
	if !w.homeTask.busy() {
		t.Fatal("returning from configuration cleared a pending check")
	}
	w.setup.active = true
	s.Frame()
	checkDisabled("系统配置", true)
	w.setup.active = false
	w.homeTask = activity{}
	w.openSettings()
	w.modelTask.operation = changing
	s.Frame()
	checkDisabled("原生模式", true)
	checkDisabled("自定义模式", true)
}

func TestTabArtwork(t *testing.T) {
	for name, image := range map[string]*ui.Bitmap{
		"原生模式": scienceBitmap, "自定义模式": managerIcon, "Magpie": magpieLogo, "ChatGPT": chatGPTLogo,
	} {
		if image == nil {
			t.Errorf("%s failed to decode", name)
		}
	}
}
