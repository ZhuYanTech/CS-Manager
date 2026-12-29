package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMacLocalWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		actions    []string
		want       []string
		fail       bool
	}{
		{"cold start and reopen", "", []string{"launch-local", "launch-local", "stop"}, []string{"serve", "open", "open", "stop"}, false},
		{"headless", "", []string{"start", "start", "stop", "stop"}, []string{"serve", "stop"}, false},
		{"invalid status", "unknown", []string{"launch-local"}, nil, true},
		{"failed start", "fail", []string{"launch-local"}, []string{"serve"}, true},
		{"delayed readiness", "delay", []string{"launch-local"}, []string{"serve", "open"}, false},
		{"another invocation starting", "contended", []string{"launch-local"}, []string{"serve", "open"}, false},
		{"browser unavailable", "browser-fails", []string{"launch-local"}, []string{"serve", "open"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cli := filepath.Join(dir, "claude-science")
			t.Setenv("CS_FIXTURE_DIR", dir)
			t.Setenv("CS_FIXTURE_MODE", tc.mode)
			const fixture = `#!/bin/sh
cd "$CS_FIXTURE_DIR" || exit 1
case "$1" in
status)
  if test "$CS_FIXTURE_MODE" = unknown; then printf '{}'; exit 0; fi
  if test -f ready; then printf '{"running":true}'; exit 0; fi
  if test -f starting; then mv starting ready; fi
  printf '{"running":false}'; exit 1 ;;
serve)
  echo serve >> calls
  test "$*" = 'serve --detached --no-browser --host 127.0.0.1 --port 0 --sandbox-port 0' || exit 2
  test "$CS_FIXTURE_MODE" != fail || exit 3
  if test "$CS_FIXTURE_MODE" = contended; then touch starting; exit 4; fi
  if test "$CS_FIXTURE_MODE" = delay; then touch starting; else touch ready; fi ;;
open) echo open >> calls; test -f ready && test "$CS_FIXTURE_MODE" != browser-fails ;;
stop) echo stop >> calls; rm -f ready ;;
*) exit 2 ;;
esac
`
			if err := os.WriteFile(cli, []byte(fixture), 0700); err != nil {
				t.Fatal(err)
			}
			for _, action := range tc.actions {
				if err := controlInstance(t.Context(), cli, action); (err != nil) != tc.fail {
					t.Fatalf("%s: %v", action, err)
				}
			}
			b, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil && !(errors.Is(err, os.ErrNotExist) && len(tc.want) == 0) {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(b)); got != strings.Join(tc.want, "\n") {
				t.Fatalf("actions %q, want %v", got, tc.want)
			}
		})
	}
}

func TestMacHomeInstanceControls(t *testing.T) {
	w := window{page: homePage, ready: true}
	screen := ui.NewTester(w.view, 690, 480)
	button := func(label string, disabled bool) {
		t.Helper()
		b, ok := screen.AccessByRole(ui.RoleButton, label)
		if !ok || b.Disabled != disabled {
			t.Fatalf("button %q, want disabled=%v", label, disabled)
		}
	}
	button("一键安装", false)
	openSettingsPane(t, screen, versionsPage)
	w.feedErr = errors.New("官方更新源返回 HTTP 503")
	screen.Frame()
	if !screen.HasText("最新版本待确认") || !screen.HasText("官方更新源返回 HTTP 503。点「检查版本」重试。") {
		t.Fatal("failed release check should explain why and how to retry")
	}
	button("安装官方版", false)
	backToLauncher(t, screen)
	w.state.DetectedPath = "/Applications/Claude Science.app"
	screen.Frame()
	button("启动 APP", true)
	w.state.Installed.Official = true
	w.feedPending = true // The installation scan is independent of the release feed.
	screen.Frame()
	button("启动 APP", false)
	running := true
	w.state.LocalRunning = &running
	screen.Frame()
	button("启动 APP", false)
	button("打开网页端", false)
	if err := screen.Click("停止本地实例"); err != nil {
		t.Fatal(err)
	}
	button("确认停止", false)
	if err := screen.Click("取消"); err != nil || w.confirm != "" {
		t.Fatalf("cancel: %v, %q", err, w.confirm)
	}
	w.feedErr = nil
	w.feedPending = false
	openSettingsPane(t, screen, versionsPage)
	w.state.Installed.Version = "0.1.77"
	w.state.Latest = "0.1.76"
	screen.Frame()
	if !screen.HasText("本机版本较新") {
		t.Fatal("an installation ahead of the feed must not be labeled as the latest feed release")
	}
}

func TestBrowserRetryUsesFreshLinkAndRedactsErrors(t *testing.T) {
	app, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(app, "Contents", "Resources", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	const fixture = `#!/bin/sh
case "$1" in
status) echo '{"running":true,"port":4321}' ;;
url) echo "http://127.0.0.1:4321/?nonce=$CS_FIXTURE_NONCE" ;;
*) exit 3 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "claude-science"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	prev := openExternal
	t.Cleanup(func() { openExternal = prev })
	var calls []string
	openExternal = func(target string) error {
		calls = append(calls, target)
		if len(calls) == 1 {
			return errors.New("cannot open " + target)
		}
		return nil
	}
	const prefix = "http://127.0.0.1:4321/?nonce="
	t.Setenv("CS_FIXTURE_NONCE", "first")
	if err := openOfficialWeb(t.Context(), app, nil); err == nil || strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "默认浏览器") {
		t.Fatal("the browser error should not expose the single-use link")
	}
	for _, nonce := range []string{"second", "third"} {
		t.Setenv("CS_FIXTURE_NONCE", nonce)
		if err := openOfficialWeb(t.Context(), app, nil); err != nil {
			t.Fatalf("repeated browser handoff failed: %v", err)
		}
	}
	if len(calls) != 3 || calls[0] != prefix+"first" || calls[1] != prefix+"second" || calls[2] != prefix+"third" {
		t.Fatal("browser link was cached or dropped")
	}
}

func TestOfficialWorkspaceLinkMatchesRunningDaemon(t *testing.T) {
	cli := filepath.Join(t.TempDir(), "cs")
	const fixture = `#!/bin/sh
case "$1" in
status) test ! -f "$0.checked" || exit 1; touch "$0.checked"; echo '{"running":true,"port":4321}' ;;
url) echo 'http://127.0.0.1:4321/desktop-test' ;;
*) exit 3 ;;
esac
`
	if err := os.WriteFile(cli, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := localWindowURL(t.Context(), cli)
	if err != nil || got != "http://127.0.0.1:4321/desktop-test" {
		t.Fatalf("wrong test destination: %v", err)
	}
	for _, bad := range []string{"http://127.0.0.1:4322/login", "http://example.org@127.0.0.1:4321/", "file:///tmp/a", "http://127.0.0.1:4321/\nhttps://example.org"} {
		if _, err := checkedWindowURL(bad, 4321); err == nil {
			t.Error("invalid destination accepted")
		}
	}
}

func TestLocalWorkspaceLinkRequiresOneNonce(t *testing.T) {
	const origin = "http://127.0.0.1:4321"
	for _, path := range []string{"/?nonce=fixture", "?nonce=fixture"} {
		if got, err := checkedLocalWorkspaceURL(origin+path, 4321); err != nil || got != origin+path {
			t.Fatalf("valid local link rejected: %v", err)
		}
	}
	for _, path := range []string{"/", "/?nonce=", "/?nonce=a&nonce=b", "/?nonce=a&dest=/", "/?nonce=a#login", "/login?nonce=a"} {
		if _, err := checkedLocalWorkspaceURL(origin+path, 4321); err == nil {
			t.Errorf("invalid local link accepted: %s", path)
		}
	}
}

func TestLocalLaunchPreservesExistingInvalidBundle(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Claude Science.app")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	if err := localInstanceAction(t.Context(), app, "launch-local"); err == nil {
		t.Fatal("unverified app launched")
	}
	files, err := os.ReadDir(filepath.Dir(app))
	if err != nil || len(files) != 1 || files[0].Name() != "Claude Science.app" {
		t.Fatalf("unexpected install attempt: %v, %v", files, err)
	}
}
