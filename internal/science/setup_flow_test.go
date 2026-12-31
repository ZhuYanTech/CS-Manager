package science

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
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
			distros = []string{DefaultDistro}
			return nil
		},
		init: func(_ context.Context, name string, fresh bool) error {
			if name != DefaultDistro || !fresh {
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
	if err != nil || msg != RestartMessage || marker != DefaultDistro || len(calls) != 1 {
		t.Fatal(calls, marker, msg, err)
	}
	if ShouldResume(State{WSLStage: "restart", WSLPending: marker}) || !ShouldResume(State{WSLStage: "distro", WSLPending: marker}) || ShouldResume(State{WSLStage: "available"}) {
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

func TestWindowsSetupRegistrationAndRetry(t *testing.T) {
	var calls []string
	var marker string
	var registered, installed bool
	ops := setupSteps{
		save:  func(name string) error { marker = name; return nil },
		ready: func(context.Context) (bool, error) { return true, nil },
		list: func(context.Context) ([]string, error) {
			if registered {
				return []string{DefaultDistro}, nil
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
	if msg, err := ops.run(t.Context(), "distro", "", nil); err == nil || msg != "" || marker != DefaultDistro {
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
	if msg, err := ops.run(ctx, "enable", "", nil); err == nil || msg == RestartMessage {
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
		return []string{DefaultDistro}, nil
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
		{DefaultDistro, DefaultDistro, now, false},
		{"restart\n" + DefaultDistro, DefaultDistro, now.Add(-time.Hour), true},
		{"restart\n" + DefaultDistro, DefaultDistro, now.Add(time.Hour), false},
		{"", "", now, false},
	} {
		if err := SavePending(tc.saved); err != nil {
			t.Fatal(err)
		}
		if name, restart, err := pendingSetup(tc.boot); err != nil || name != tc.name || restart != tc.restart {
			t.Fatal(name, restart, err)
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
			names = []string{DefaultDistro}
			return true, nil
		},
		init: func(_ context.Context, name string, fresh bool) error {
			if fresh {
				return errors.New("interrupted during initialization")
			}
			initialized = name == DefaultDistro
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
	if _, err := ops.run(t.Context(), "distro", "", nil); err == nil || pending != DefaultDistro || deployed {
		t.Fatal(err, pending)
	}
	if _, err := ops.run(t.Context(), "available", pending, nil); err != nil || !deployed || pending != "" {
		t.Fatal(err, pending)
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
			return []byte(Version), nil
		case strings.Contains(script, "claude-science status"):
			return []byte(`{"running":false}`), nil
		default:
			return []byte("ready"), nil
		}
	}
	s, err := ScanWindows(t.Context(), "", "", false, host, run, nil)
	if err != nil || !s.WindowsReady() || s.DetectedPath != "Ubuntu" || s.WSL[0].Running == nil {
		t.Fatal(s, err)
	}
}
