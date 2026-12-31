package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSetupRebootAndResume(t *testing.T) {
	var calls []string
	var marker string
	var distros []string
	ready := false
	ops := setupSteps{
		save:    func(s string) error { marker = s; return nil },
		restart: func(s string) error { marker = s; return nil },
		enable:  func(context.Context) error { calls = append(calls, "enable"); return needsRestart },
		list:    func(context.Context) ([]string, error) { return distros, nil },
		ready:   func(context.Context) (bool, error) { return ready, nil },
		install: func(context.Context, bool) error {
			calls = append(calls, "ubuntu")
			distros = []string{defaultDistro}
			return nil
		},
		init: func(_ context.Context, name string, fresh bool) error {
			if name != defaultDistro || !fresh {
				t.Fatal(name, fresh)
			}
			calls = append(calls, "user")
			return nil
		},
		deploy: func(context.Context, string) error { calls = append(calls, "deploy"); return nil },
	}
	ctx := t.Context()
	progress := func(int, string) {}
	msg, err := ops.run(ctx, "enable", "", progress)
	if err != nil || msg != restartMessage || marker != defaultDistro || len(calls) != 1 {
		t.Fatal(calls, marker, msg, err)
	}
	if shouldResume(updateState{WSLStage: "restart", WSLPending: marker}) || !shouldResume(updateState{WSLStage: "distro", WSLPending: marker}) || shouldResume(updateState{WSLStage: "available"}) {
		t.Fatal("unexpected resume decision")
	}
	ready = true
	_, err = ops.run(ctx, "distro", marker, progress)
	if err != nil || marker != "" || !reflect.DeepEqual(calls, []string{"enable", "ubuntu", "user", "deploy"}) {
		t.Fatal(calls, marker, err)
	}
	ready = false
	ops.enable = func(context.Context) error { return errors.New("UAC denied") }
	_, err = ops.run(ctx, "enable", "", progress)
	if err == nil || marker != "" {
		t.Fatal("denied authorization must clear pending setup")
	}
}

func TestWSLOnboardingActions(t *testing.T) {
	for _, stage := range []string{"enable", "distro", "available"} {
		w := window{ready: true, state: updateState{WSLStage: stage}}
		screen := ui.NewTester(w.view, 620, 410)
		button, ok := screen.AccessByRole(ui.RoleButton, "开始准备")
		if !ok || button.Disabled {
			t.Fatalf("missing setup action for %s", stage)
		}
	}
	running := true
	w := window{ready: true, path: "Debian", state: updateState{WSLStage: "available", WSLLinux: []string{"Debian"}, WSL: []runtimeInstall{{Distro: "Debian", Version: "0.1.76", Running: &running}}}}
	screen := ui.NewTester(w.wslView, 700, 720)
	if err := screen.Click("停止 CS 后台"); err != nil {
		t.Fatal(err)
	}
	if _, ok := screen.AccessByRole(ui.RoleButton, "确认停止"); !ok || w.homeTask.busy() {
		t.Fatal("stop confirmation missing")
	}
}

func TestWindowsSetupRegistrationAndRetry(t *testing.T) {
	var calls []string
	var marker string
	var registered, installed bool
	ops := setupSteps{
		save:  func(name string) error { marker = name; return nil },
		ready: func(context.Context) (bool, error) { return true, nil },
		list: func(context.Context) ([]string, error) {
			if registered {
				return []string{defaultDistro}, nil
			}
			return nil, nil
		},
		install: func(ctx context.Context, web bool) error {
			if !web {
				calls = append(calls, "store")
				return errors.New("store blocked")
			}
			calls = append(calls, "web")
			return nil
		},
		register: func(context.Context) (bool, error) {
			if calls[len(calls)-1] == "store" {
				return false, nil
			}
			calls = append(calls, "register")
			registered = true
			return true, nil
		},
		init: func(_ context.Context, name string, fresh bool) error {
			if !registered || fresh == installed {
				t.Fatal("wrong first-run decision")
			}
			calls = append(calls, "init")
			return nil
		},
		deploy: func(context.Context, string) error {
			calls = append(calls, "deploy")
			if !installed {
				installed = true
				return errors.New("network")
			}
			return nil
		},
	}
	if msg, err := ops.run(t.Context(), "distro", "", nil); err == nil || msg != "" || marker != defaultDistro {
		t.Fatal(msg, err, marker)
	}
	if msg, err := ops.run(t.Context(), "available", marker, nil); err != nil || msg != installSucceeded || marker != "" {
		t.Fatal(msg, err, marker)
	}
	if !slices.Equal(calls, []string{"store", "web", "register", "init", "deploy", "init", "deploy"}) {
		t.Fatal(calls)
	}
}

func TestWindowsSetupBoundaries(t *testing.T) {
	ctx := t.Context()
	ops := setupSteps{
		save:   func(string) error { return nil },
		ready:  func(context.Context) (bool, error) { return false, nil },
		enable: func(context.Context) error { return nil },
	}
	if msg, err := ops.run(ctx, "enable", "", nil); err == nil || msg == restartMessage {
		t.Fatal(msg, err)
	}
	ops.ready = func(context.Context) (bool, error) { return true, nil }
	listErr := errors.New("list failed")
	ops.list = func(context.Context) ([]string, error) { return nil, listErr }
	if _, err := ops.run(ctx, "distro", "", nil); !errors.Is(err, listErr) {
		t.Fatal(err)
	}
	ops.list = func(context.Context) ([]string, error) { return nil, nil }
	if _, err := ops.run(ctx, "available", "Debian", nil); err == nil {
		t.Fatal("changed target")
	}
	ops.install = func(context.Context, bool) error { return errors.New("安装失败") }
	ops.register = func(context.Context) (bool, error) { return false, nil }
	if msg, err := ops.run(ctx, "distro", "", nil); err == nil || msg != "" {
		t.Fatal(msg, err)
	}
	listed := 0
	ok, err := waitForUbuntu(ctx, func(context.Context) ([]string, error) {
		listed++
		if listed == 1 {
			return nil, listErr
		}
		if listed < 3 {
			return []string{"Debian"}, nil
		}
		return []string{defaultDistro}, nil
	}, time.Second, time.Millisecond)
	if !ok || err != nil || listed != 3 {
		t.Fatal(ok, listed, err)
	}
	ok, err = waitForUbuntu(ctx, ops.list, time.Millisecond, time.Second)
	if ok || err != nil {
		t.Fatal(ok, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = waitForUbuntu(canceled, ops.list, time.Minute, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestWindowsCheckpoints(t *testing.T) {
	dir := t.TempDir()
	for _, env := range []string{"APPDATA", "HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(env, dir)
	}
	now := time.Now()
	for _, tc := range []struct {
		saved, name string
		boot        time.Time
		restart     bool
	}{
		{defaultDistro, defaultDistro, now, false},
		{"restart\n" + defaultDistro, defaultDistro, now.Add(-time.Hour), true},
		{"restart\n" + defaultDistro, defaultDistro, now.Add(time.Hour), false},
		{"", "", now, false},
	} {
		if err := savePending(tc.saved); err != nil {
			t.Fatal(err)
		}
		if name, restart, err := pendingSetup(tc.boot); err != nil || name != tc.name || restart != tc.restart {
			t.Fatal(name, restart, err)
		}
	}
}

func TestWindowsScanAndGate(t *testing.T) {
	for _, tc := range []struct {
		name, env, version, stage string
		ready                     bool
	}{
		{"off", "", "", "enable", false},
		{"empty", "", "", "distro", false},
		{"packages", "missing", scienceVersion, "available", false},
		{"cli", "ready", "", "available", false},
		{"old", "ready", "0.1.75", "available", false},
		{"done", "ready", scienceVersion, "available", true},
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
			s, err := scanWindows(t.Context(), "", "", false, host, run, nil)
			if err != nil || s.WSLStage != tc.stage || s.windowsReady() != tc.ready {
				t.Fatal(s, err)
			}
			w := window{ready: true, state: s}
			w.selectDistro(s, "")
			if w.preparingWindows() == tc.ready {
				t.Fatal("gate", w.state)
			}
			w.state.WSLPending = defaultDistro
			if !w.preparingWindows() {
				t.Fatal("pending setup bypassed gate")
			}
		})
	}
}

func TestWindowsPreparationPage(t *testing.T) {
	for _, mode := range []int{officialWorkspaceMode, localWorkspaceMode} {
		w := window{page: modelsPage, state: updateState{WSLStage: "checking"}, homeTask: activity{operation: reading}}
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
		w.state.WSLStage, w.state.WSLPending = "restart", defaultDistro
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
		w.page, w.path, w.homeTask, w.promptPending = homePage, defaultDistro, activity{}, false
		w.state = updateState{WSLStage: "available", WSLLinux: []string{defaultDistro}, WSLEnv: map[string]string{defaultDistro: "ready"}, WSL: []runtimeInstall{{Distro: defaultDistro, Version: scienceVersion}}}
		w.syncDistro()
		screen.Frame()
		if screen.HasText("环境准备") || !screen.HasText(officialWorkspace) || !screen.HasText(localWorkspace) {
			t.Fatal(screen.Texts())
		}
	}
}

func TestStagedUbuntuResumesAfterRegistration(t *testing.T) {
	var names []string
	var pending string
	var initialized, deployed bool
	ops := setupSteps{
		ready: func(context.Context) (bool, error) { return true, nil },
		save:  func(name string) error { pending = name; return nil },
		list:  func(context.Context) ([]string, error) { return names, nil },
		install: func(_ context.Context, web bool) error {
			if web || len(names) != 0 {
				t.Fatal("unnecessary download")
			}
			return errors.New("already staged")
		},
		register: func(context.Context) (bool, error) {
			names = []string{defaultDistro}
			return true, nil
		},
		init: func(_ context.Context, name string, fresh bool) error {
			if fresh {
				return errors.New("interrupted during initialization")
			}
			initialized = name == defaultDistro
			return nil
		},
		deploy: func(context.Context, string) error {
			if !initialized {
				t.Fatal("installed before initialization")
			}
			deployed = true
			return nil
		},
	}
	if _, err := ops.run(t.Context(), "distro", "", nil); err == nil || pending != defaultDistro || deployed {
		t.Fatal(err, pending)
	}
	if _, err := ops.run(t.Context(), "available", pending, nil); err != nil || !deployed || pending != "" {
		t.Fatal(err, pending)
	}
}

func TestUbuntuAutomaticUserSetup(t *testing.T) {
	for _, env := range []string{"user", "unavailable"} {
		w := window{ready: true, path: defaultDistro, state: updateState{WSLStage: "available", WSLLinux: []string{defaultDistro}, WSLEnv: map[string]string{defaultDistro: env}}}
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
				w.state.WSLPending = defaultDistro
			} else {
				w.homeTask = activity{failed: true, notice: "用户验证未通过"}
			}
		}
	}
}

func TestScanUsesManagedAccount(t *testing.T) {
	host := func(context.Context) (bool, error) { return true, nil }
	run := func(_ context.Context, args ...string) ([]byte, error) {
		if slices.Equal(args, []string{"--list", "--verbose"}) {
			return []byte("* Ubuntu    Running    2"), nil
		}
		if slices.Equal(args[:3], []string{"--distribution", "Ubuntu", "--exec"}) {
			return []byte("user"), nil
		}
		if !slices.Equal(args[:5], []string{"--distribution", "Ubuntu", "--user", "csmanager", "--exec"}) {
			t.Fatal("unexpected write or wrong account", args)
		}
		script := args[len(args)-1]
		switch {
		case strings.Contains(script, "claude-science --version"):
			return []byte(scienceVersion), nil
		case strings.Contains(script, "claude-science status"):
			return []byte(`{"running":false}`), nil
		default:
			return []byte("ready"), nil
		}
	}
	s, err := scanWindows(t.Context(), "", "", false, host, run, nil)
	if err != nil || !s.windowsReady() || s.DetectedPath != "Ubuntu" || s.WSL[0].Running == nil {
		t.Fatal(s, err)
	}
}
