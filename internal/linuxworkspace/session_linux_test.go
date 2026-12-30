package linuxworkspace

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const fakeNonce = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

func TestCheckedURL(t *testing.T) {
	const good = "http://127.0.0.1:4466/?nonce=" + fakeNonce
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
		want := strings.Replace(good, "127.0.0.1", host, 1)
		got, err := checkedURL("Login URL: "+want+"\n", 4466)
		if err != nil || got != want || !ValidLink(got) {
			t.Fatalf("valid link rejected: %v", err)
		}
	}
	for _, bad := range []string{
		good + " " + good, good + "&next=external", good + "#fragment", good + "&nonce=" + fakeNonce,
		strings.Replace(good, "127.0.0.1", "localhost.example.org", 1),
		strings.Replace(good, "127.0.0.1", "x@127.0.0.1", 1),
		strings.Replace(good, "4466", "4467", 1),
		strings.Replace(good, fakeNonce, "%0a", 1),
	} {
		if got, err := checkedURL(bad, 4466); got != "" || !errors.Is(err, errURL) || strings.Contains(err.Error(), fakeNonce) {
			t.Fatalf("returned or exposed bad link: %v", err)
		}
	}
	for _, port := range []string{"0", "080", "65536", "-1"} {
		if ValidLink(strings.Replace(good, "4466", port, 1)) {
			t.Fatalf("accepted invalid port %q", port)
		}
	}
}

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "csm-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestModelSocket(t *testing.T) {
	home := shortDir(t)
	s := &Session{home: home}
	provider := strings.Repeat("a", 64)
	socket := filepath.Join(home, ".model-"+provider[:16])
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	// A non-socket at the same path must never be removed.
	if err := os.WriteFile(socket, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.listen(provider, handler); !errors.Is(err, errStorage) {
		t.Fatal("replaced ordinary file")
	}
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	stale.Close()
	if err := s.listen(provider, handler); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if info, err := os.Stat(socket); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("socket not private")
	}
	if err := (&Session{home: home}).listen(provider, handler); !errors.Is(err, errBusy) {
		t.Fatal("claimed live socket")
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
	}}
	defer client.CloseIdleConnections()
	for _, test := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/v1/models", 204},
		{"POST", "/v1/messages", 204},
		{"POST", "/v1/messages/count_tokens?beta=true", 204},
		{"GET", "/v1/messages", 405},
		{"POST", "/other", 404},
	} {
		req, err := http.NewRequest(test.method, "http://localhost"+test.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != test.want {
			t.Fatalf("%s %s: got %d", test.method, test.path, res.StatusCode)
		}
	}
	s.Close()
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("socket was not removed")
	}
}

// A copy of this test binary acts as the CLI, including a real /proc PID.
// No real installation, login, user project or network service is touched.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && filepath.Base(os.Args[0]) == filepath.Base(executable) && os.Getenv("CS_MANAGER_HOME_ROOT") != "" {
		os.Exit(fakeCLI())
	}
	os.Exit(m.Run())
}

func fakeCLI() int {
	home := os.Getenv("HOME")
	if home != filepath.Join(os.Getenv("CS_MANAGER_HOME_ROOT"), "home") || os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("CODEX_HOME") != "" {
		return 1
	}
	data := filepath.Join(home, ".claude-science")
	lock := filepath.Join(data, "operon.lock")
	switch os.Args[1] {
	case "serve":
		if strings.Join(os.Args[2:], " ") != "--no-browser --host 127.0.0.1 --port 0 --sandbox-port 0" {
			return 1
		}
		if os.WriteFile(lock, []byte(strconv.Itoa(os.Getpid())), 0600) != nil {
			return 1
		}
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(lock); err != nil {
				return 0
			}
			time.Sleep(10 * time.Millisecond)
		}
	case "url":
		fmt.Println("http://localhost:4466/?nonce=" + fakeNonce)
	case "stop":
		if os.Remove(lock) != nil {
			return 1
		}
	case "status":
		pid, err := os.ReadFile(lock)
		if err != nil {
			fmt.Println(`{"running":false}`)
			return 0
		}
		active := 0
		if _, err := os.Stat(filepath.Join(home, "busy")); err == nil {
			active = 1
		}
		_, disabled := os.Stat(filepath.Join(home, "disabled"))
		fmt.Printf(`{"running":true,"pid":%s,"port":4466,"started_at":"today","daemon":{"data_dir":%q,"boot":"serving","require_token":true,"skip_approvals":false,"sandbox_active":%t,"active_frames":%d,"active_conversations":0}}`, pid, data, disabled != nil, active)
	default:
		return 1
	}
	return 0
}

func TestSessionLifecycle(t *testing.T) {
	if os.Geteuid() == 0 {
		if s, err := acquire(); s != nil || err == nil {
			t.Fatal("accepted root")
		}
		t.Skip("requires a regular user")
	}
	t.Setenv("HOME", shortDir(t))
	t.Setenv("OPENAI_API_KEY", "must-not-leak")
	t.Setenv("CODEX_HOME", "/not-the-user")
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	s, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := acquire(); !errors.Is(err, errBusy) {
		t.Fatal("another supervisor claimed the same home")
	}
	if err := s.prepareHome(); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cli, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	files := testFiles(cli)
	if err := s.publish(ctx, files); err != nil {
		t.Fatal(err)
	}
	if err := s.start(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := s.status(ctx)
	if err != nil || !*v.Running {
		t.Fatal("start failed", err)
	}
	s.Close()
	again, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err := again.publish(ctx, files); err != nil {
		t.Fatal(err)
	}
	if err := again.start(ctx); err != nil {
		t.Fatal(err)
	}
	if current, err := again.status(ctx); err != nil || current.PID != v.PID {
		t.Fatal("daemon was not reused", err)
	}
	if link, err := again.URL(ctx); err != nil || !strings.HasSuffix(link, fakeNonce) {
		t.Fatal("valid URL was rejected", err)
	}
	files["local-instance.json"] = []byte("next")
	if err := again.publish(ctx, files); err == nil {
		t.Fatal("replaced a running instance")
	}
	busy := filepath.Join(again.home, "busy")
	if err := os.WriteFile(busy, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := again.Stop(ctx); err == nil {
		t.Fatal("stopped active work")
	}
	if err := os.Remove(busy); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(again.home, "disabled"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := again.URL(ctx); !errors.Is(err, errSandbox) {
		t.Fatal("allowed link without sandbox", err)
	}
	again.Close()
	if err := Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Stop(ctx); err != nil {
		t.Fatal("stop not idempotent", err)
	}
	idle, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	if err := idle.publish(ctx, files); err != nil {
		t.Fatal("failed to update idle installation", err)
	}
}
