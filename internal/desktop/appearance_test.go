package desktop

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestAppearanceSwitch(t *testing.T) {
	w, _ := newSubscriptionWindow(t)
	models := w.library.file
	if appearances[loadAppearance(models)].source != mygo.ThemeSystem {
		t.Fatal("first launch must follow the system")
	}
	s := ui.NewTester(w.view, 620, 410)
	check := func(label string) {
		t.Helper()
		nav, ok := s.AccessByRole(ui.RoleRadioGroup, "页面导航")
		if !ok || nav.Bounds.X+nav.Bounds.W/2 != 310 {
			t.Fatalf("navigation is not centered: %v", nav.Bounds)
		}
		edge := nav.Bounds.X + nav.Bounds.W
		for _, option := range appearances {
			b, ok := s.AccessByRole(ui.RoleRadio, option.label)
			r := b.Bounds
			if !ok || b.Checked != (option.label == label) || r.W < 24 || r.H < 24 || r.X < edge || r.Y+r.H > 50 {
				t.Fatalf("appearance %q, expected %q, bounds %v, selected %v", option.label, label, r, b.Checked)
			}
			edge = r.X + r.W
		}
		group, ok := s.AccessByRole(ui.RoleRadioGroup, "外观")
		if !ok || edge > 620 || group.Bounds.Y != nav.Bounds.Y || group.Bounds.H != nav.Bounds.H {
			t.Fatalf("appearance and navigation misaligned: %v %v", group.Bounds, nav.Bounds)
		}
		if i := loadAppearance(models); i != w.appearance || appearances[i].label != label {
			t.Fatalf("appearance after restart = %q, want %q", appearances[i].label, label)
		}
	}
	check("跟随系统")
	clickControl(t, s, ui.RoleRadio, "深色")
	check("深色")
	clickControl(t, s, ui.RoleRadio, "系统配置")
	w.toast = strings.Repeat("外观已切换", 30)
	s.Frame()
	for _, label := range []string{"跟随系统", "深色", "浅色", "返回首页", "设置"} {
		if s.HasText(label) {
			t.Fatalf("settings unexpectedly shows %q", label)
		}
	}
	clickControl(t, s, ui.RoleRadio, "自定义模式")
	check("深色")
	clickControl(t, s, ui.RoleRadio, "浅色")
	check("浅色")
	clickControl(t, s, ui.RoleRadio, "跟随系统")
	check("跟随系统")
	if _, err := os.Stat(models); !os.IsNotExist(err) {
		t.Fatal("changing appearance touched model preferences")
	}
	if err := os.WriteFile(appearanceFile(models), []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if appearances[loadAppearance(models)].source != mygo.ThemeSystem {
		t.Fatal("unrecognized settings should fall back to system appearance")
	}
}

func TestPageAccentsFollowAppearance(t *testing.T) {
	w, _ := newSubscriptionWindow(t)
	var got ui.Color
	screen := ui.NewTester(func(c *ui.Context) {
		w.view(c)
		got = c.Theme().Accent
	}, 620, 410)
	for _, theme := range []struct {
		dark        bool
		blue, green string
	}{{false, "#2869B6", "#176959"}, {true, "#8ABCF6", "#8BD9B9"}} {
		screen.SetDark(theme.dark)
		for _, page := range []struct {
			name  string
			mode  int
			color string
		}{{homePage, officialWorkspaceMode, "#DB6F4C"}, {modelsPage, officialWorkspaceMode, theme.blue},
			{homePage, localWorkspaceMode, theme.green}, {modelsPage, localWorkspaceMode, theme.blue}} {
			w.page, w.workspaceMode = page.name, page.mode
			screen.Frame()
			if got != ui.Hex(page.color) {
				t.Fatalf("page %s mode %d dark=%v got %v, want %s", w.page, w.workspaceMode, theme.dark, got, page.color)
			}
		}
	}
}
