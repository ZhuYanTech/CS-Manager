package linuxcs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serve stays alive in its own subprocess. status only becomes ready after
// startup, and stop completes asynchronously as it does on a busy machine.
const fixtureCLI = `#!/bin/sh
set -eu
cd "$HOME"
printf '%s\n' "$*" >> calls
case "$1" in
  --version) echo 'claude-science 1.2.3 (release, public)' ;;
  status)
    if [ -f malformed ]; then echo '{}'; exit 0; fi
    if [ -f ready ]; then echo '{"running":true}'; exit 0; fi
    echo '{"running":false}'; exit 1 ;;
  serve)
    [ "$*" = 'serve --no-browser --port 8765' ] || exit 2
    [ ! -f fail ] || exit 3
    /bin/sleep 0.2
    : > ready
    while [ ! -f stop ] && [ -d "$HOME" ]; do /bin/sleep 0.05; done
    /bin/rm -f ready ;;
  url) [ -f ready ] && /bin/cat url ;;
  stop) [ -f stuck ] || : > stop ;;
  *) exit 2 ;;
esac
`

func put(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (home, path string) {
	t.Helper()
	home = t.TempDir()
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", dir)
	path = filepath.Join(dir, executable)
	put(t, path, fixtureCLI, 0700)
	put(t, filepath.Join(dir, "xdg-open"), "#!/bin/sh\n[ \"$#\" = 1 ] && printf '%s' \"$1\" > \"$HOME/opened\"\n", 0700)
	return home, path
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFind(t *testing.T) {
	_, local := fixture(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	first := filepath.Join(dir, executable)
	put(t, first, "", 0600)
	if got := Find(); got != local {
		t.Fatalf("Find = %q, want local executable %q", got, local)
	}
	if err := os.Chmod(first, 0700); err != nil {
		t.Fatal(err)
	}
	if got := Find(); got != first {
		t.Fatalf("Find = %q, want PATH executable %q", got, first)
	}
}

func TestLifecycle(t *testing.T) {
	home, path := fixture(t)
	ctx := t.Context()
	check := func(want bool) {
		t.Helper()
		v, state, err := Status(ctx, path)
		if v != "1.2.3" || err != nil || state == nil || *state != want {
			t.Fatalf("Status = (%q, %v, %v), want 1.2.3 and running=%t", v, state, err, want)
		}
	}
	check(false)
	launchCtx, cancel := context.WithCancel(ctx)
	err := Launch(launchCtx, path, false)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	check(true)
	calls := filepath.Join(home, "calls")
	if strings.Contains(read(t, calls), "url\n") {
		t.Fatal("headless launch requested a sign-in URL")
	}
	const target = "http://127.0.0.1:8765/login?token=fixture&next=%2F"
	put(t, filepath.Join(home, "url"), target, 0600)
	if err := Launch(ctx, path, true); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(home, "opened")) != target {
		t.Fatal("opener received an incorrect URL")
	}
	if err := Stop(ctx, path); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := Stop(ctx, path); err != nil {
		t.Fatal(err)
	}
	log := read(t, calls)
	if strings.Count(log, "serve ") != 1 || strings.Count(log, "stop\n") != 1 {
		t.Fatalf("unexpected command sequence %q", log)
	}
}

func TestRejectURLBeforeOpening(t *testing.T) {
	home, path := fixture(t)
	put(t, filepath.Join(home, "ready"), "", 0600)
	for _, value := range []string{
		"https://example.com", "http://localhost.example.com", "http://localhost@evil.test",
		"http://evil.test@localhost", `http://evil.test\@localhost`, "file://localhost",
		"http://localhost:65536", "http://localhost http://evil.test",
	} {
		put(t, filepath.Join(home, "url"), value+"/?token=sensitive", 0600)
		err := Launch(t.Context(), path, true)
		if err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("unsafe URL accepted or disclosed for %q", value)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "opened")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opener invoked or could not verify its absence")
	}
}

func TestUnknownStatus(t *testing.T) {
	home, path := fixture(t)
	put(t, filepath.Join(home, "malformed"), "", 0600)
	v, state, err := Status(t.Context(), path)
	if v != "1.2.3" || state != nil || err == nil {
		t.Fatalf("unexpected status (%q, %v, %v)", v, state, err)
	}
	if Launch(t.Context(), path, false) == nil || Stop(t.Context(), path) == nil {
		t.Fatal("unknown status reported as success")
	}
	if strings.Trim(read(t, filepath.Join(home, "calls")), "\n") != "--version\nstatus\nstatus\nstatus" {
		t.Fatal("unknown state triggered a lifecycle command")
	}
}

func TestFailedTransitions(t *testing.T) {
	home, path := fixture(t)
	put(t, filepath.Join(home, "fail"), "", 0600)
	if err := Launch(t.Context(), path, false); err == nil {
		t.Fatal("serve exited without becoming ready")
	}
	put(t, filepath.Join(home, "ready"), "", 0600)
	put(t, filepath.Join(home, "stuck"), "", 0600)
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	if err := Stop(ctx, path); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop did not verify shutdown until deadline: %v", err)
	}
}
