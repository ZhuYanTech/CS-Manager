package linuxworkspace

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostrelay"
	"github.com/ZhuYanTech/CS-Manager/resources/workspace"
)

// Optional native smoke test. No account, browser or model inference.
func TestPinnedLinuxSession(t *testing.T) { checkPinned(t, "") }

// Use the exact helper embedded into the Windows distribution. A real second
// process has access only to an isolated Science home and its pipe to the host.
func TestPinnedWSLSession(t *testing.T) {
	relay := os.Getenv("CS_TEST_WSL_RELAY")
	if relay == "" {
		t.Skip("requires the built Linux relay")
	}
	checkPinned(t, relay)
}

func checkPinned(t *testing.T, relay string) {
	source := os.Getenv("CS_TEST_PINNED_LINUX")
	if source == "" || runtime.GOARCH != "amd64" {
		t.Skip("requires official Linux x64 0.1.76 and a working sandbox")
	}
	t.Setenv("HOME", shortDir(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"fixture"}],"has_more":false}`))
	})
	if relay != "" {
		t.Log("starting the WSL helper with no Codex installation in the guest")
		bin := filepath.Join(os.Getenv("HOME"), ".local/bin")
		if err := os.MkdirAll(bin, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(source, filepath.Join(bin, "claude-science")); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, relay)
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin"}
		host, err := hostrelay.Start(cmd, handler)
		if err != nil {
			t.Fatal(err)
		}
		defer host.Close()
		if _, err := host.Call(ctx, hostrelay.Command{Action: "open", Model: "fixture", Provider: strings.Repeat("a", 64)}); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := host.Call(ctx, hostrelay.Command{Action: "stop"}); err != nil {
				t.Error(err)
			}
		}()
		link, err := host.Call(ctx, hostrelay.Command{Action: "url"})
		if err != nil {
			t.Fatal(err)
		}
		checkPinnedCatalog(t, ctx, link)
		return
	}
	t.Log("starting independent Science service")
	s, err := Open(ctx, source, "fixture", strings.Repeat("a", 64), workspace.Bootstrap, workspace.Adapter, handler)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func() {
		if err := s.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	t.Log("checking protected loopback URL")
	link, err := s.URL(ctx)
	if err != nil {
		t.Fatal(err)
	}
	checkPinnedCatalog(t, ctx, link)
}

func checkPinnedCatalog(t *testing.T, ctx context.Context, link string) {
	if !ValidLink(link) {
		t.Fatal("missing protected project link")
	}

	t.Log("checking native session and project model catalog")
	u, _ := url.Parse(link)
	origin := "http://" + u.Host
	jar, _ := cookiejar.New(nil)
	client := http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{}, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	request := func(method, path, body string, expected ...int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		if err != nil {
			t.Fatal("invalid request")
		}
		req.Header.Set("Origin", origin)
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Accept", "text/html")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("loopback request failed on %s", path)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil || !slices.Contains(expected, resp.StatusCode) {
			t.Fatalf("%s returned %d", path, resp.StatusCode)
		}
		return b
	}
	request("GET", "/api/models", "", 401)
	form := url.Values{"nonce": {u.Query().Get("nonce")}, "dest": {"/"}}
	request("POST", "/api/auth/nonce", form.Encode(), 200, 302, 303)
	request("GET", "/", "", 200)
	var auth struct {
		API  bool `json:"api_mode"`
		Skip bool `json:"dangerously_skip_approvals"`
	}
	if json.Unmarshal(request("GET", "/api/auth/status", "", 200), &auth) != nil || !auth.API || auth.Skip {
		t.Fatal("expected local API mode and approvals")
	}
	var catalog struct {
		Default string `json:"default_model_id"`
		Models  struct{ Anthropic []struct{ ID string } }
	}
	if json.Unmarshal(request("GET", "/api/models", "", 200), &catalog) != nil || catalog.Default != "fixture" || len(catalog.Models.Anthropic) != 1 || catalog.Models.Anthropic[0].ID != "fixture" {
		t.Fatal("workspace did not load the selected model")
	}
}
