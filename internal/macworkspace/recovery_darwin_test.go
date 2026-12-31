package macworkspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestAbandonedWorkspaceLock(t *testing.T) {
	home, err := os.MkdirTemp("/private/tmp", "csm-lock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	root := filepath.Join(home, ".claude-science")
	app := filepath.Join(home, "fixture.bundle")
	cli := filepath.Join(app, "Contents/Resources/bin/claude-science")
	for _, dir := range []string{root, filepath.Dir(cli)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(cli, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	path, sock := filepath.Join(root, "operon.lock"), filepath.Join(root, "daemon.sock")
	recycled, err := json.Marshal(daemonLock{PID: os.Getpid(), Port: 1, StartedAt: "past", RequireToken: true, Sock: sock})
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{recycled, []byte("{")} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		lease, err := lockWorkspace(home)
		if err != nil {
			t.Fatal(err)
		}
		_, err = inspectDaemon(t.Context(), app, home)
		lease.Close()
		if err == nil {
			t.Fatal("ignored held lease")
		}
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		_, err = inspectDaemon(t.Context(), app, home)
		listener.Close()
		if current, readErr := os.ReadFile(path); err == nil || readErr != nil || !bytes.Equal(current, data) {
			t.Fatal("disturbed metadata while control socket was live")
		}
		if s, err := inspectDaemon(t.Context(), app, home); err != nil || s.Running {
			t.Fatalf("could not recover stale state: %v", err)
		}
		for _, name := range []string{path, sock} {
			if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stale entry remains: %s", name)
			}
		}
	}
	if err := os.Symlink(cli, path); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectDaemon(t.Context(), app, home); err == nil {
		t.Fatal("accepted a symlink as an abandoned lock")
	}
}
