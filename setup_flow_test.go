package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSetupRebootAndResume(t *testing.T) {
	var calls []string
	var marker string
	var distros []string
	ops := setupSteps{save: func(s string) error { marker = s; return nil }, enable: func(context.Context) error { calls = append(calls, "enable"); return needsRestart }, list: func(context.Context) ([]string, error) { return distros, nil }, ready: func(context.Context) bool { return true }, install: func(context.Context) error {
		calls = append(calls, "ubuntu")
		distros = []string{defaultDistro}
		return nil
	}, init: func(context.Context, string) error { calls = append(calls, "user"); return nil }, deploy: func(context.Context, string) error { calls = append(calls, "deploy"); return nil }, launch: func(string) error { calls = append(calls, "launch"); return nil }}
	ctx := context.Background()
	progress := func(string) {}
	msg, err := ops.run(ctx, "enable", "", progress)
	if err != nil || msg != restartMessage || marker != defaultDistro || len(calls) != 1 {
		t.Fatal(calls, marker, msg, err)
	}
	if shouldResume(updateState{WSLStage: "restart", WSLPending: marker}) || !shouldResume(updateState{WSLStage: "distro", WSLPending: marker}) || shouldResume(updateState{WSLStage: "available"}) {
		t.Fatal("unexpected resume decision")
	}
	_, err = ops.run(ctx, "distro", marker, progress)
	if err != nil || marker != "" || !reflect.DeepEqual(calls, []string{"enable", "ubuntu", "user", "deploy", "launch"}) {
		t.Fatal(calls, marker, err)
	}
	ops.enable = func(context.Context) error { return errors.New("UAC denied") }
	_, err = ops.run(ctx, "enable", "", progress)
	if err == nil || marker != "" {
		t.Fatal("denied authorization must clear pending setup")
	}
}

func TestWSLOnboardingActions(t *testing.T) {
	for _, tc := range []struct{ stage, label string }{{"enable", "启用 WSL2 并部署 CS"}, {"distro", "安装 Ubuntu 并部署 CS"}, {"available", "部署官方 CS"}} {
		w := window{ready: true, state: updateState{WSLStage: tc.stage}}
		screen := ui.NewTester(w.wslView, 700, 720)
		button, ok := screen.AccessByRole(ui.RoleButton, tc.label)
		if !ok || button.Disabled {
			t.Fatalf("missing setup action for %s", tc.stage)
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
