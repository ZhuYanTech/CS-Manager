package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestNavigateToLocalWorkspace(t *testing.T) {
	w := window{page: homePage}
	screen := ui.NewTester(w.view, 850, 640)
	if err := screen.Click(chatPage); err != nil {
		t.Fatal(err)
	}
	if !screen.HasText("本地对话") {
		t.Fatal(screen.Texts())
	}
	el, ok := screen.AccessByRole(ui.RoleButton, "发送")
	if !ok || !el.Disabled {
		t.Fatal("empty message must not be sendable")
	}
	if err := screen.Click(aboutPage); err != nil {
		t.Fatal(err)
	}
	if !screen.HasText("检查管理器更新") {
		t.Fatal(screen.Texts())
	}
}
