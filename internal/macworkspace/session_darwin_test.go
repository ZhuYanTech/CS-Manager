package macworkspace

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestWorkspaceLinkRequiresSameDaemon(t *testing.T) {
	// Keep the socket path short enough for Darwin even with a long TMPDIR.
	root, err := os.MkdirTemp("/private/tmp", "csm-link-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	socket := filepath.Join(root, "daemon.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0600); err != nil {
		t.Fatal(err)
	}
	status := daemonStatus{Running: true, PID: os.Getpid(), Port: 4123, StartedAt: "one", DataDir: root}
	writeLock := func(generation string) {
		data, _ := json.Marshal(daemonLock{PID: status.PID, Port: status.Port, StartedAt: generation, Sock: socket, RequireToken: true})
		if err := os.WriteFile(filepath.Join(root, "operon.lock"), data, 0600); err != nil {
			t.Error(err)
		}
	}
	writeLock(status.StartedAt)
	var calls atomic.Int32
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/nonce" {
			t.Error("unexpected session request")
		}
		switch calls.Add(1) {
		case 1:
			// Matching origin and generation.
		case 2:
			io.WriteString(w, `{"url_host":"invalid.local","port":4123,"nonce":"fixture"}`)
			return
		case 3:
			writeLock("replaced")
		default:
			t.Error("contacted a replacement daemon")
		}
		io.WriteString(w, `{"url_host":"::1","port":4123,"nonce":"fixture"}`)
	})}
	defer server.Close()
	go server.Serve(listener)
	if got, err := workspaceLink(t.Context(), status); err != nil || got != "http://[::1]:4123/?nonce=fixture" {
		t.Fatalf("valid link rejected: %v", err)
	}
	for _, reason := range []string{"unexpected host", "changed during request", "already replaced"} {
		if got, err := workspaceLink(t.Context(), status); err == nil || got != "" {
			t.Errorf("returned a link for %s", reason)
		}
	}
	if calls.Load() != 3 {
		t.Fatal("did not check the lock before and after nonce issuance")
	}
}

func TestShutdownRequiresExplicitIdleCounts(t *testing.T) {
	zero, busy := 0, 1
	s := daemonStatus{Running: true, ActiveFrames: &zero, ActiveConversations: &zero}
	if !s.idle() {
		t.Fatal("idle daemon rejected")
	}
	for _, counts := range [][2]*int{{nil, &zero}, {&zero, nil}, {&busy, &zero}, {&zero, &busy}} {
		s.ActiveFrames, s.ActiveConversations = counts[0], counts[1]
		if s.idle() {
			t.Fatal("missing or active task counts must prevent shutdown")
		}
	}
}
