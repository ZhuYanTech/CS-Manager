package hostrelay

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const childFlag = "CS_MANAGER_PIPE_TEST"

// An actual second process, without TCP, Codex, WSL or any application data.
// Keep the wire on stdout entirely separate from the Go test runner's output.
func TestRelayProcess(t *testing.T) {
	if os.Getenv(childFlag) != "1" {
		t.Skip("invoked by the parent test")
	}
	ctx, cancel := context.WithCancel(context.Background())
	Run(ctx, os.Stdin, os.Stdout, func(ctx context.Context, cmd Command, models http.Handler) Reply {
		switch cmd.Action {
		case "open":
			return Reply{URL: cmd.Provider + "/" + cmd.Model}
		case "models":
			return exerciseModels(ctx, models)
		case "wait":
			w := httptest.NewRecorder()
			models.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", "/v1/models", nil))
			return Reply{URL: "stale"}
		case "cancel":
			cancel()
		default:
			return Reply{Error: "unexpected action"}
		}
		return Reply{}
	})
	cancel()
	os.Stderr.WriteString("closed\n")
	os.Exit(0)
}

func imageBody() string {
	// The relay is byte-transparent. A synthetic multi-MiB image part forces
	// HTTP/2 flow control to advance across many frames and OS pipe buffers.
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&buf, image.NewGray(image.Rect(0, 0, 2048, 1152))); err != nil {
		panic(err)
	}
	return `{"model":"fixture","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` +
		base64.StdEncoding.EncodeToString(buf.Bytes()) + `"}}]}]}`
}

func exerciseModels(ctx context.Context, models http.Handler) Reply {
	for _, tc := range [][2]string{
		{"GET", control}, {"POST", control}, {"GET", "/other"}, {"PUT", "/v1/models"},
		{"GET", "/v1/../manager/session"}, {"GET", "/%76%31/models"},
		{"GET", "/v1/messages"}, {"POST", "/v1/models"}, {"HEAD", "/v1/models"},
	} {
		w := httptest.NewRecorder()
		models.ServeHTTP(w, httptest.NewRequestWithContext(ctx, tc[0], tc[1], nil))
		if w.Code != 404 && w.Code != 405 {
			return Reply{Error: "unexpectedly forwarded " + strings.Join(tc[:], " ")}
		}
	}
	var group sync.WaitGroup
	failures := make(chan string, 3)
	for _, tc := range []struct{ method, path, body, want string }{
		{"GET", "/v1/models", "", "catalog"},
		{"POST", "/v1/messages/count_tokens", `{"text":"count"}`, "count"},
		{"POST", "/v1/messages?beta=true", imageBody(), "data: first\n\ndata: last\n\n"},
	} {
		group.Go(func() {
			r := httptest.NewRequestWithContext(ctx, tc.method, tc.path, strings.NewReader(tc.body))
			r.Host = "other.invalid"
			r.Header.Set("Cookie", "private")
			r.Header.Set("Authorization", "private")
			w := httptest.NewRecorder()
			models.ServeHTTP(w, r)
			if w.Code != 200 || w.Body.String() != tc.want || !w.Flushed {
				failures <- fmt.Sprintf("%s: HTTP %d, bytes=%d, flush=%t", tc.path, w.Code, w.Body.Len(), w.Flushed)
			}
		})
	}
	group.Wait()
	close(failures)
	if msg := <-failures; msg != "" {
		return Reply{Error: msg}
	}
	return Reply{URL: "ok"}
}

type childExit chan struct{}

func (c childExit) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("closed")) {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

func startTestHost(t *testing.T, handler http.HandlerFunc) *Host {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelayProcess$")
	cmd.Env = []string{childFlag + "=1", "GORACE=atexit_sleep_ms=0"}
	exited := make(childExit, 1)
	cmd.Stderr = exited
	h, err := Start(cmd, handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.Close()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("Run did not return on disconnect")
		}
	})
	return h
}

func TestSubprocessRelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var arrived atomic.Int32
	ready := make(chan struct{})
	h := startTestHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Host != "manager" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("wrong destination, protocol or credentials")
		}
		if arrived.Add(1) == 3 {
			close(ready)
		}
		select {
		case <-ready:
		case <-ctx.Done():
			t.Error("model requests were not concurrent")
			return
		}
		got, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		switch r.Method + " " + r.RequestURI {
		case "GET /v1/models":
			io.WriteString(w, "catalog")
		case "POST /v1/messages/count_tokens":
			if string(got) != `{"text":"count"}` {
				t.Error("count request changed")
			}
			io.WriteString(w, "count")
		case "POST /v1/messages?beta=true":
			if string(got) != imageBody() {
				t.Error("image request changed")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: first\n\n")
			http.NewResponseController(w).Flush()
			io.WriteString(w, "data: last\n\n")
		default:
			t.Errorf("unexpected model route %q", r.RequestURI)
		}
	})
	if _, err := h.Call(ctx, Command{Action: "unknown"}); err == nil || err.Error() != "unexpected action" {
		t.Fatalf("missing rejection: %v", err)
	}
	if got, err := h.Call(ctx, Command{Action: "models"}); err != nil || got != "ok" || arrived.Load() != 3 {
		t.Fatalf("proxy result %q, requests %d: %v", got, arrived.Load(), err)
	}
	var callers sync.WaitGroup
	for i := range 8 {
		callers.Go(func() {
			model := fmt.Sprintf("model-%d", i)
			got, err := h.Call(ctx, Command{Action: "open", Model: model, Provider: "host"})
			if err != nil || got != "host/"+model {
				t.Errorf("mismatched reply %q: %v", got, err)
			}
		})
	}
	callers.Wait()
	h.Close()
	h.Close()
	if _, err := h.Call(ctx, Command{Action: "open"}); !errors.Is(err, errPipe) {
		t.Fatalf("closed host: %v", err)
	}
}

func TestRelayCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, stopped := make(chan struct{}), make(chan struct{})
	h := startTestHost(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	})
	result := make(chan error, 1)
	go func() { _, err := h.Call(ctx, Command{Action: "wait"}); result <- err }()
	select {
	case <-started:
	case <-time.After(6 * time.Second):
		t.Fatal("request did not reach host")
	}
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	queued := make(chan error, 1)
	go func() { _, err := h.Call(short, Command{Action: "open"}); queued <- err }()
	select {
	case err := <-queued:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("queued request: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("queued call ignored deadline")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("active call: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("active call did not stop")
	}
	select {
	case <-stopped:
	case <-time.After(4 * time.Second):
		t.Fatal("server-side model request was not canceled")
	}
	select {
	case <-h.Done():
	default:
		t.Error("connection still usable after abandoning reply")
	}
}

func TestRelayChildCancel(t *testing.T) {
	h := startTestHost(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected inference") })
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	if _, err := h.Call(ctx, Command{Action: "cancel"}); !errors.Is(err, errPipe) {
		t.Fatalf("child cancellation: %v", err)
	}
}
