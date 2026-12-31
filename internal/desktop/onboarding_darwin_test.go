package desktop

import (
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

func TestOldBuildNeedsConfirmation(t *testing.T) {
	previous := science.PinnedSource()
	previous.Version = "0.1.75"
	w := window{ready: true, state: science.State{DetectedPath: "/Applications/Claude Science.app", Installed: previous}}
	s := ui.NewTester(w.view, 620, 410)
	if !s.HasText("检测到旧版 0.1.75，请更新至 0.1.76") || s.HasText("启动 APP") {
		t.Fatal(s.Texts())
	}
	clickControl(t, s, ui.RoleButton, "一键更新")
	if w.confirm != "install" || w.setup.active || w.homeTask.busy() || !s.HasText("确认更新") {
		t.Fatal(s.Texts())
	}
	clickControl(t, s, ui.RoleButton, "取消")
	if w.confirm != "" || w.setup.active || w.homeTask.busy() || !s.HasText("一键更新") {
		t.Fatal("cancel did not leave the old build intact", s.Texts())
	}
	w.state.Installed.Version = science.Version
	w.state.Installed.CDHash = "incorrect"
	s.Frame()
	if s.HasText("一键更新") || s.HasText("启动 APP") || w.state.Ready() {
		t.Fatal("unexpected build with the right version passed validation")
	}
}

func TestInstallationProgressAndReturnHome(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		w := window{ready: true, setup: installFlow{active: true, detail: "正在校验", percent: 73}}
		s := ui.NewTester(w.view, 620, 410)
		s.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		if !s.HasText("73%") || !s.HasText("正在校验") || s.HasText("一键安装") {
			t.Fatal(s.Texts())
		}
		w.state = science.State{DetectedPath: "/Applications/Claude Science.app", Installed: science.PinnedSource()}
		w.setup = installFlow{succeeded: true, percent: 100}
		s.Frame()
		s.Advance(500 * time.Millisecond)
		if !s.HasText("安装成功 · "+science.Version) || s.HasText("启动 APP") {
			t.Fatal(s.Texts())
		}
		s.Advance(1200 * time.Millisecond)
		if w.setup.succeeded || !s.HasText("启动 APP") {
			t.Fatal("did not enter home", s.Texts())
		}
		s.Advance(time.Second)
		if s.FramePending() {
			t.Fatal("installation kept animating after success")
		}
	}
}
