package main

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNavigateToLocalWorkspace(t *testing.T) {
	w := window{page: homePage}
	screen := ui.NewTester(w.view, 850, 640)
	if runtime.GOOS != "darwin" {
		if err := screen.Click(aboutPage); err != nil {
			t.Fatal(err)
		}
	} else if err := screen.Click("自定义模型"); err != nil {
		t.Fatal(err)
	}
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
	back := aboutPage
	if runtime.GOOS == "darwin" {
		back = "返回启动页"
	}
	if err := screen.Click(back); err != nil {
		t.Fatal(err)
	}
	if !screen.HasText("检查管理器更新") {
		t.Fatal(screen.Texts())
	}
}
