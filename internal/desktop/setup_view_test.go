package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

func TestWSLOnboardingActions(t *testing.T) {
	for _, stage := range []string{"enable", "distro", "available"} {
		w := window{ready: true, state: science.State{WSLStage: stage}}
		screen := ui.NewTester(w.view, 620, 410)
		button, ok := screen.AccessByRole(ui.RoleButton, "开始准备")
		if !ok || button.Disabled {
			t.Fatalf("missing setup action for %s", stage)
		}
	}
	running := true
	w := window{ready: true, path: "Debian", state: science.State{WSLStage: "available", WSLLinux: []string{"Debian"}, WSL: []science.RuntimeInstall{{Distro: "Debian", Version: "0.1.76", Running: &running}}}}
	screen := ui.NewTester(w.wslView, 700, 720)
	if err := screen.Click("停止 CS 后台"); err != nil {
		t.Fatal(err)
	}
	if _, ok := screen.AccessByRole(ui.RoleButton, "确认停止"); !ok || w.homeTask.busy() {
		t.Fatal("stop confirmation missing")
	}
}

func TestWindowsScanAndGate(t *testing.T) {
	for _, tc := range []struct {
		name, env, version, stage string
		ready                     bool
	}{
		{"off", "", "", "enable", false},
		{"empty", "", "", "distro", false},
		{"packages", "missing", science.Version, "available", false},
		{"cli", "ready", "", "available", false},
		{"old", "ready", "0.1.75", "available", false},
		{"done", "ready", science.Version, "available", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			host := func(context.Context) (bool, error) { called = true; return tc.name != "off", nil }
			run := func(ctx context.Context, args ...string) ([]byte, error) {
				if !called || tc.name == "off" {
					t.Fatal("distro command before WSL enabled")
				}
				if args[0] == "--list" {
					if tc.name == "empty" {
						if args[1] == "--verbose" {
							return nil, errors.New("no distributions")
						}
						return nil, nil
					}
					return []byte("* Ubuntu-24.04     Stopped     2\r\n"), nil
				}
				script := args[len(args)-1]
				if strings.Contains(script, "--version") && strings.Contains(script, "claude-science") {
					return []byte(tc.version), nil
				}
				if strings.Contains(script, "claude-science status") {
					return []byte(`{"running":false}`), nil
				}
				return []byte(tc.env), nil
			}
			s, err := science.ScanWindows(t.Context(), "", "", false, host, run, nil)
			if err != nil || s.WSLStage != tc.stage || s.WindowsReady() != tc.ready {
				t.Fatal(s, err)
			}
			w := window{ready: true, state: s}
			w.selectDistro(s, "")
			if w.preparingWindows() == tc.ready {
				t.Fatal("gate", w.state)
			}
			w.state.WSLPending = science.DefaultDistro
			if !w.preparingWindows() {
				t.Fatal("pending setup bypassed gate")
			}
		})
	}
}

func TestWindowsPreparationPage(t *testing.T) {
	for _, mode := range []int{officialWorkspaceMode, localWorkspaceMode} {
		w := window{page: modelsPage, state: science.State{WSLStage: "checking"}, homeTask: activity{operation: reading}}
		w.workspaceMode = mode
		w.promptPending = true
		screen := ui.NewTester(w.view, 620, 410)
		assertSetup := func(label string) {
			t.Helper()
			screen.Frame()
			if !screen.HasText("环境准备") || !screen.HasText(label) || screen.HasText(officialWorkspace) || screen.HasText(localWorkspace) || screen.HasText("系统配置") || w.confirm != "" {
				t.Fatal(screen.Texts(), w.confirm)
			}
		}
		assertSetup("检测中")
		w.ready, w.homeTask = true, activity{}
		w.state.WSLStage, w.state.WSLPending = "restart", science.DefaultDistro
		assertSetup("等待重启")
		if _, ok := screen.AccessByRole(ui.RoleButton, "继续准备"); ok || !screen.HasText("取消准备") {
			t.Fatal(screen.Texts())
		}
		w.state.WSLStage = "distro"
		assertSetup("继续准备")
		w.setup = installFlow{active: true, percent: 68, detail: "正在校验"}
		w.homeTask = activity{operation: changing}
		assertSetup("68%")
		if screen.HasText("重新检测") || screen.HasText("取消准备") {
			t.Fatal(screen.Texts())
		}
		w.setup = installFlow{}
		w.homeTask = activity{failed: true, notice: strings.Repeat("Ubuntu 注册尚未完成，请稍后重试。已下载的组件会保留。", 2)}
		screen.SetDark(true)
		assertSetup("重试")
		for _, label := range []string{"重试", "重新检测", "取消准备"} {
			b, ok := screen.AccessByRole(ui.RoleButton, label)
			if !ok || b.Disabled || b.Offscreen || b.Bounds.Y+b.Bounds.H > 410 || b.Bounds.X+b.Bounds.W > 620 {
				t.Fatal(label, b.Bounds)
			}
		}
		w.page, w.path, w.homeTask, w.promptPending = homePage, science.DefaultDistro, activity{}, false
		w.state = science.State{WSLStage: "available", WSLLinux: []string{science.DefaultDistro}, WSLEnv: map[string]string{science.DefaultDistro: "ready"}, WSL: []science.RuntimeInstall{{Distro: science.DefaultDistro, Version: science.Version}}}
		w.syncDistro()
		screen.Frame()
		if screen.HasText("环境准备") || !screen.HasText(officialWorkspace) || !screen.HasText(localWorkspace) {
			t.Fatal(screen.Texts())
		}
	}
}

func TestUbuntuAutomaticUserSetup(t *testing.T) {
	for _, env := range []string{"user", "unavailable"} {
		w := window{ready: true, path: science.DefaultDistro, state: science.State{WSLStage: "available", WSLLinux: []string{science.DefaultDistro}, WSLEnv: map[string]string{science.DefaultDistro: env}}}
		screen := ui.NewTester(w.view, 620, 410)
		for _, action := range []string{"开始准备", "继续准备", "重试"} {
			screen.Frame()
			b, ok := screen.AccessByRole(ui.RoleButton, action)
			if !ok || b.Disabled || b.Offscreen {
				t.Fatal(env, action, screen.Texts())
			}
			if action == "开始准备" {
				if !screen.HasText("待初始化") {
					t.Fatal(screen.Texts())
				}
				w.state.WSLPending = science.DefaultDistro
			} else {
				w.homeTask = activity{failed: true, notice: "用户验证未通过"}
			}
		}
	}
}
