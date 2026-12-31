package desktop

import (
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

func TestLinuxControls(t *testing.T) {
	active := true
	w := window{ready: true, state: science.State{Available: true, ChannelAvailable: true, Linux: &science.LinuxHost{Distro: "Ubuntu", Desktop: true}}}
	s := ui.NewTester(w.linuxView, 720, 700)
	b, ok := s.AccessByRole(ui.RoleButton, "安装官方 CS")
	if !ok || b.Disabled {
		t.Fatal("missing install")
	}
	w.path = "/usr/bin/claude-science"
	w.state.Running = true
	w.state.Linux.Active = &active
	s = ui.NewTester(w.linuxView, 720, 700)
	b, ok = s.AccessByRole(ui.RoleButton, "更新官方 CS")
	if ok {
		t.Fatal("update while running")
	}
	if e := s.Click("停止 CS 后台"); e != nil {
		t.Fatal(e)
	}
	if _, ok = s.AccessByRole(ui.RoleButton, "确认停止"); !ok || w.homeTask.busy() {
		t.Fatal("must confirm stop")
	}
	s.Key(0, ui.KeyEnter)
	if w.confirm != "" || w.homeTask.busy() {
		t.Fatal("Enter should cancel by default")
	}
	active, w.state.Running = false, false
	w.state.Latest = "1.1.0"
	s.Frame()
	if s.HasText("停止 CS 后台") || s.HasText("启动网页端") || s.HasText("打开网页端") {
		t.Fatal(s.Texts())
	}
}
