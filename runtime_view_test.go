package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestWslPickerRequiresDetectedInstall(t *testing.T) {
	w := window{ready: true}
	screen := ui.NewTester(w.wslView, 650, 500)
	button, ok := screen.AccessByRole(ui.RoleButton, "在浏览器中打开 CS")
	if ok {
		t.Fatal("launch available without a detected distro")
	}
	w.state.WSL = []runtimeInstall{{Distro: "Ubuntu", Version: "0.1.76"}, {Distro: "Debian", Version: "0.1.75"}}
	w.path = "Debian"
	screen = ui.NewTester(w.wslView, 650, 500)
	button, ok = screen.AccessByRole(ui.RoleButton, "在浏览器中打开 CS")
	if !ok || button.Disabled || !screen.HasText("已安装 CS 0.1.75") {
		t.Fatal(screen.Texts())
	}
}

func TestWSLStopTargetsSelectedDistro(t *testing.T) {
	active := true
	w := window{ready: true, path: "Debian", state: updateState{WSLStage: "available", WSLLinux: []string{"Ubuntu", "Debian"}, WSL: []runtimeInstall{{Distro: "Debian", Version: "1.0", Running: &active}}}}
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
