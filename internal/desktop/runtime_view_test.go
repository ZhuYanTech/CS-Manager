package desktop

import (
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

func TestWslPickerRequiresDetectedInstall(t *testing.T) {
	w := window{ready: true}
	screen := ui.NewTester(w.wslView, 650, 500)
	if screen.HasText("启动网页端") || screen.HasText("打开网页端") {
		t.Fatal("launch available without a detected distro")
	}
	w.state.WSL = []science.RuntimeInstall{{Distro: "Ubuntu", Version: "0.1.76"}, {Distro: "Debian", Version: "0.1.75"}}
	w.path = "Debian"
	screen = ui.NewTester(w.wslView, 650, 500)
	if screen.HasText("启动网页端") || screen.HasText("打开网页端") || !screen.HasText("已安装 CS 0.1.75") {
		t.Fatal(screen.Texts())
	}
}

func TestWSLStopTargetsSelectedDistro(t *testing.T) {
	active := true
	w := window{ready: true, path: "Debian", state: science.State{WSLStage: "available", WSLLinux: []string{"Ubuntu", "Debian"}, WSL: []science.RuntimeInstall{{Distro: "Debian", Version: "1.0", Running: &active}}}}
	s := ui.NewTester(w.wslView, 460, 440)
	if err := s.Click("停止 CS 后台"); err != nil {
		t.Fatal(err)
	}
	if !s.HasText("停止 Debian 中的 CS？") {
		t.Fatal(s.Texts())
	}
	s.Key(0, ui.KeyEscape)
	if w.confirm != "" || w.homeTask.busy() || w.path != "Debian" {
		t.Fatal("escape did not cancel stop")
	}
}
