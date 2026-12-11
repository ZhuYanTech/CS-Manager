package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestWslPickerRequiresDetectedInstall(t *testing.T) {
	w := window{ready: true}
	screen := ui.NewTester(w.wslView, 650, 500)
	button, ok := screen.AccessByRole(ui.RoleButton, "在浏览器中打开 CS")
	if !ok || !button.Disabled {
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

func TestModelCatalogIsIndependentOfReply(t *testing.T) {
	w := window{prefs: modelPrefs{Base: "localhost:3425", Model: "demo", Protocol: anthropicProtocol}, models: []string{"demo"}, catalogBase: "localhost:3425", catalogProtocol: anthropicProtocol}
	screen := ui.NewTester(w.chat, 650, 700)
	if !screen.HasText("目录已连接 · 1 个模型") || screen.HasText("模型回复已验证 · demo") {
		t.Fatal(screen.Texts())
	}
	w.verified = w.prefs
	screen = ui.NewTester(w.chat, 650, 700)
	if !screen.HasText("模型回复已验证 · demo") {
		t.Fatal(screen.Texts())
	}
	w.prefs.Protocol = openAIProtocol
	screen = ui.NewTester(w.chat, 650, 700)
	if screen.HasText("目录已连接 · 1 个模型") || screen.HasText("模型回复已验证 · demo") {
		t.Fatal("stale indicator after switching protocol")
	}
}
