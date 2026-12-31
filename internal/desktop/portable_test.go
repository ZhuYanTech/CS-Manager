package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo/ui"
)

type mockProject struct {
	link          string
	stops, closes int
	stopErr       error
}

func (s *mockProject) URL(context.Context) (string, error) { return s.link, nil }
func (s *mockProject) Stop(context.Context) error          { s.stops++; return s.stopErr }
func (s *mockProject) Close()                              { s.closes++ }

func TestPortableHomeActions(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		t.Run(platform, func(t *testing.T) {
			w, finish := newSubscriptionWindow(t)
			active := false
			target := "Ubuntu-24.04"
			w.ready, w.path = true, target
			w.state.WSLLinux = []string{target}
			w.state.WSL = []science.RuntimeInstall{{Distro: target, Version: "0.1.76", Running: &active}}
			view := func(c *ui.Context) { w.portableControls(c, w.path, true) }
			if platform == "linux" {
				target = "/home/me/.local/bin/claude-science"
				w.path = target
				w.state.Linux = &science.LinuxHost{Distro: "Ubuntu", Active: &active, Desktop: true}
				w.state.Installed.Version = "0.1.76"

			}
			w.refreshSubscription(true)
			finish()
			s := &mockProject{link: "http://127.0.0.1:1234/?nonce=" + strings.Repeat("a", 64)}
			var opened int
			p := w.subscription.preference()
			w.portable = &portableLauncher{
				start: func(_ context.Context, path, model, provider string, models http.Handler) (portableSession, error) {
					if path != target || model != p.Model || provider != providerID(p, chatGPTProtocol) {
						return nil, errors.New("wrong project or subscription")
					}
					recorder := httptest.NewRecorder()
					models.ServeHTTP(recorder, httptest.NewRequest("GET", "/v1/models", nil))
					body := recorder.Body.String()
					if recorder.Code != 200 || !strings.Contains(body, "gpt-main") || !strings.Contains(body, "gpt-test") || strings.Contains(body, "pro") {
						return nil, errors.New("unexpected model catalog")
					}
					return s, nil
				},
				browse: func(uri string) error {
					if uri != s.link {
						return errors.New("wrong link")
					}
					opened++
					return nil
				},
			}
			tt := ui.NewTester(view, 500, 480)
			clickControl(t, tt, ui.RoleButton, "配置 ChatGPT")
			if w.page != modelsPage || w.sourceTab != chatGPTTab {
				t.Fatal("wrong settings tab")
			}
			w.preferSubscription()
			finish()
			w.page = homePage
			tt.Frame()
			clickControl(t, tt, ui.RoleButton, "启动自定义模式")
			if !w.blocksClose() {
				t.Fatal("close while launching")
			}
			finish()
			tt.Frame()
			if opened != 1 || w.homeTask.failed || w.portable.session != s {
				t.Fatal(tt.Texts(), w.homeTask)
			}
			w.library.items = nil
			w.subscription.elapsed = 0
			tt.Frame()
			clickControl(t, tt, ui.RoleButton, "重新打开")
			finish()
			tt.Frame()
			if opened != 2 {
				t.Fatal("lost live project")
			}
			clickControl(t, tt, ui.RoleButton, "停止自定义后台")
			if w.confirm == "" || w.homeTask.busy() {
				t.Fatal("no confirmation")
			}
			clickControl(t, tt, ui.RoleButton, "确认停止")
			finish()
			if s.stops != 1 || s.closes != 1 || w.portable.session != nil {
				t.Fatal("failed to release session")
			}
		})
	}
}

func TestPortableHostLinkAndStop(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	s := &mockProject{link: "https://example.invalid/?nonce=" + strings.Repeat("a", 64), stopErr: errors.New("busy")}
	w.portable = &portableLauncher{target: "Debian", session: s, browse: func(string) error { t.Error("opened untrusted link"); return nil }}
	w.launchPortable("Ubuntu")
	finish()
	if !w.homeTask.failed || w.portable.session != s || strings.Contains(w.homeTask.notice, "nonce") {
		t.Fatal(w.homeTask)
	}
	w.stopPortableProject()
	finish()
	if !w.homeTask.failed || s.closes != 0 {
		t.Fatal("dropped a busy session")
	}
	w.portable.close()
	if s.closes != 1 || s.stops != 1 {
		t.Fatal("quit must not stop the daemon")
	}
}

func TestPortableSavedSubscription(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	w.refreshSubscription(true)
	finish()
	p := w.subscription.preference()
	for _, bad := range []modelPrefs{{Model: "gpt-main", Protocol: magpieProtocol}, {Protocol: chatGPTProtocol, Model: "missing"}, {Protocol: chatGPTProtocol, Model: p.Model, Effort: "stale"}} {
		w.library.items = []modelPrefs{bad, p}
		if _, ok := w.portableRoute(); ok {
			t.Fatalf("unexpected route %+v", bad)
		}
	}
	w.library.items = []modelPrefs{p}
	w.subscription.selectModel("gpt-test", "high")
	route, ok := w.portableRoute()
	if !ok || route.choice != p || !slices.Equal(route.ids, []string{"gpt-test", "gpt-main"}) {
		t.Fatal(route)
	}
	w.subscription.elapsed = 0
	if _, ok := w.portableRoute(); ok {
		t.Fatal("unchecked selection")
	}
	w.subscription.elapsed = time.Second
	w.subscription.catalog.Models = nil
	if _, ok := w.portableRoute(); ok {
		t.Fatal("missing catalog")
	}
	var called []string
	mux := route.handler(chatGPTProtocol, func(_ context.Context, model, effort string, h []localmodel.Message, tools []byte) (string, error) {
		called = append(called, model+"/"+effort)
		return "synthetic", nil
	})
	send := func(path, model string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/messages"+path, strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"fixture"}]}`))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		data, _ := io.ReadAll(rr.Result().Body)
		if rr.Code != status {
			t.Fatalf("unexpected %d %s", rr.Code, data)
		}
	}
	send("/count_tokens", "gpt-main", 200)
	send("", "not-listed", 400)
	if len(called) != 0 {
		t.Fatal("unexpected inference")
	}
	send("", "gpt-main", 200)
	send("", "gpt-test", 200)
	if !slices.Equal(called, []string{"gpt-main/medium", "gpt-test/"}) {
		t.Fatal(called)
	}
}

type remoteProject struct {
	*mockProject
	done chan struct{}
}

func (s *remoteProject) Done() <-chan struct{} { return s.done }

func TestPortableDisconnectAndRecovery(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	w.refreshSubscription(true)
	finish()
	w.library.items = []modelPrefs{w.subscription.preference()}
	remote := &remoteProject{mockProject: &mockProject{link: "http://localhost:3210/?nonce=" + strings.Repeat("5", 64)}, done: make(chan struct{})}
	stopped := ""
	w.portable = &portableLauncher{
		start: func(context.Context, string, string, string, http.Handler) (portableSession, error) {
			return remote, nil
		},
		stop:   func(_ context.Context, target string) error { stopped = target; return nil },
		browse: func(string) error { return nil },
	}
	w.launchPortable("Ubuntu")
	finish()
	if w.portable.session != remote || w.homeTask.failed {
		t.Fatal(w.homeTask)
	}
	close(remote.done)
	finish()
	if w.portable.session != nil || w.portable.target != "Ubuntu" || remote.closes != 1 || remote.stops != 0 {
		t.Fatal("lost connection was not released safely")
	}
	w.path = "Debian"
	w.subscription.catalog.Models = nil
	w.stopPortableProject()
	finish()
	if stopped != "Ubuntu" || w.portable.target != "" || w.homeTask.failed {
		t.Fatal("recovery was misdirected", stopped)
	}
}

func TestPortableStartFailure(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	w.refreshSubscription(true)
	finish()
	w.library.items = []modelPrefs{w.subscription.preference()}
	w.portable = &portableLauncher{
		start: func(context.Context, string, string, string, http.Handler) (portableSession, error) {
			return nil, errors.New("existing project")
		},
	}
	w.launchPortable("Debian")
	finish()
	if !w.homeTask.failed || w.portable.session != nil || w.portable.target != "Debian" || w.blocksClose() {
		t.Fatal("failed startup lost the recovery target")
	}
}
