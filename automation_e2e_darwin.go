//go:build e2e

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

type offlineAcceptanceTransport struct{ checks string }

func (t offlineAcceptanceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.checks != "" {
		// Count only manifest attempts. Any attempt to fetch a binary must
		// fail the offline install test, even when a later fallback succeeds.
		mark := "F"
		if req.Method != http.MethodGet || req.URL.String() != releaseBase+"app-update-darwin-arm64.json" {
			mark = "X"
		}
		f, err := os.OpenFile(t.checks, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
		if err != nil {
			panic(err)
		}
		_, err = f.WriteString(mark)
		if err = errors.Join(err, f.Close()); err != nil {
			panic(err)
		}
	}
	return nil, errors.New("离线验收已关闭官方更新请求")
}

func init() {
	root := os.Getenv("CS_MANAGER_E2E_ROOT")
	op := os.Getenv("CS_MANAGER_E2E_CONTROL")
	socket := filepath.Join(root, "manager.sock")
	if op != "" {
		// The automation plugin listens during its own init. A control process
		// must never compete with the window for its socket.
		socket = ""
	}
	if root == "" || !strings.HasPrefix(root, "/private/tmp/csm-e2e-") || filepath.Dir(root) != "/private/tmp" || filepath.Clean(root) != root ||
		os.Getenv("HOME") != filepath.Join(root, "home") || os.Getenv("MYGO_AUTOMATION") != socket {
		panic("e2e build requires a private test root, HOME, and automation socket")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		panic("unsafe e2e directory")
	}
	source := os.Getenv("CS_MANAGER_E2E_SOURCE")
	if !filepath.IsAbs(source) || filepath.Clean(source) != source {
		panic("e2e build requires an absolute official source path")
	}
	// The isolated test home must not trigger discovery of personal accounts.
	install := os.Getenv("CS_MANAGER_E2E_INSTALL") == "1"
	if install {
		if source != filepath.Join(root, "uninstalled", "Claude Science.app") ||
			os.Getenv("CS_MANAGER_E2E_INSPECT_INSTALLED") != "" || os.Getenv("CS_MANAGER_E2E_LIVE_FEED") != "" ||
			os.Getenv("CS_MANAGER_E2E_DOWNLOAD_URL") != "" {
			panic("offline installation requires a private target and disabled network")
		}
		discoverGateway = func(context.Context) (magpie.Gateway, error) {
			return magpie.Gateway{}, errors.New("离线安装验收")
		}
	} else if op == "" {
		gateway := httptest.NewServer(http.HandlerFunc(offlineGateway))
		discoverGateway = func(ctx context.Context) (magpie.Gateway, error) { return magpie.Verify(ctx, gateway.URL) }
	}
	newMacSubscription = func() *subscriptionSource {
		return &subscriptionSource{
			scan: func(context.Context) (chatgpt.Catalog, error) {
				return chatgpt.Catalog{Plan: "pro", Models: []chatgpt.Model{
					{ID: "gpt-demo", Default: true, Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
				}, Limits: []chatgpt.Limit{{Minutes: 300, UsedPercent: 24}, {Minutes: 10080, UsedPercent: 12}}}, nil
			},
		}
	}
	workspaceSupportDir = func() (string, error) { return filepath.Join(root, "support"), nil }
	if op != "" {
		result, err := acceptanceControl(op, source)
		if err != nil || json.NewEncoder(os.Stdout).Encode(result) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	// The runner owns the only writer. EOF also covers a crashed runner or
	// go test timeout. Control commands never inherit this descriptor.
	owner := os.NewFile(3, "test-owner")
	if info, err := owner.Stat(); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		panic("e2e build requires its test runner")
	}
	syscall.CloseOnExec(3)
	layout, err := userWorkspace()
	if err != nil {
		panic(err)
	}
	go func() {
		var b [1]byte
		_, _ = owner.Read(b[:])
		owner.Close()
		if err := workspaceChildren.finishTest(layout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	if target := os.Getenv("CS_MANAGER_E2E_DOWNLOAD_URL"); target != "" {
		if workspaceDownloadOrigin(target) == "" {
			panic("invalid download fixture address")
		}
		dir := filepath.Join(root, "downloads")
		mygo.App.SetPath(mygo.PathDownloads, dir)
		// Replace only the Finder handoff. WebKit writes the real file.
		revealWorkspaceDownload = func(path string) {
			if filepath.Dir(path) != dir {
				panic("download outside fixture directory")
			}
			if err := os.WriteFile(filepath.Join(root, "revealed"), []byte(filepath.Base(path)), 0600); err != nil {
				panic(err)
			}
		}
		mygo.App.WhenReady(func() {
			w := new(window)
			w.post = func(done func()) { done() }
			w.openWorkspaceWindow(target, localWorkspace)
		})
	}
	if os.Getenv("CS_MANAGER_E2E_INSPECT_INSTALLED") != "1" {
		listMacApps = func() ([]mygo.InstalledApp, error) { return nil, nil }
		managerInitialPath = func() string { return filepath.Join(root, "uninstalled", "Claude Science.app") }
	} else {
		managerInitialPath = func() string { return source }
	}
	// Never let a test hand a URL to macOS. Only the entries test accepts
	// handoffs, and its evidence contains a counter and port, never the link.
	var handoffMu sync.Mutex
	seen := make(map[[32]byte]bool)
	openExternal = func(target string) error {
		u, err := url.Parse(target)
		if os.Getenv("CS_MANAGER_E2E_ENTRIES") != "1" || err != nil {
			return errors.New("unexpected external launch in isolated test")
		}
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return errors.New("invalid test destination")
		}
		if _, err := checkedLocalWorkspaceURL(target, int(port)); err != nil {
			return errors.New("unexpected external launch in isolated test")
		}
		handoffMu.Lock()
		defer handoffMu.Unlock()
		id := sha256.Sum256([]byte(u.Query().Get("nonce")))
		if seen[id] {
			return errors.New("repeated test link")
		}
		seen[id] = true
		return os.WriteFile(filepath.Join(root, "browser-handoff"), []byte(fmt.Sprintf("%d %s", len(seen), u.Port())), 0600)
	}
	if install {
		releaseHTTP.Transport = offlineAcceptanceTransport{checks: filepath.Join(root, "feed-checks")}
	} else if os.Getenv("CS_MANAGER_E2E_LIVE_FEED") != "1" {
		releaseHTTP.Transport = offlineAcceptanceTransport{}
	}
	if os.Getenv("CS_MANAGER_E2E_COMPACT_DARK") == "1" {
		mygo.Theme.SetSource(mygo.ThemeDark)
		mygo.App.OnWindowCreated(func(win *mygo.Window) {
			win.SetSize(620, 444)
		})
	}
}

// Only available in the isolated automation build. Use the same signature,
// activity and generation checks for cleanup as the actual launcher.
func acceptanceControl(op, source string) (any, error) {
	ack := map[string]bool{"ok": true}
	if op == "source" {
		_, err := verifyWorkspaceSource(source)
		return ack, err
	}
	if op != "status" && op != "stop" {
		return nil, errors.New("invalid operation")
	}
	layout, err := userWorkspace()
	if err != nil {
		return nil, err
	}
	if _, err := installedWorkspace(layout); errors.Is(err, os.ErrNotExist) {
		if op == "stop" {
			return ack, nil
		}
		return daemonStatus{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	app, _, err := verifiedWorkspace(layout)
	if err != nil {
		return nil, err
	}
	if op == "status" {
		return inspectDaemon(ctx, app, layout.home)
	}
	// Fallback if Manager itself crashed. It can no longer spawn a child,
	// but an already exec'd CLI may still be initializing its lock.
	for {
		status, err := inspectDaemon(ctx, app, layout.home)
		if err == nil && status.Running {
			return ack, shutdownWorkspace(ctx, app, layout.home, status)
		}
		if active, check := appRunning(app); check != nil || !active {
			return ack, errors.Join(err, check)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// This gateway belongs to the disposable test window. Reject credentials
// and histories from any other provider.
func offlineGateway(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + r.URL.Path {
	case "GET /":
		fmt.Fprint(w, `{"name":"magpie","version":"0.1.0","apis":["/v1/chat/completions"]}`)
	case "GET /v1/models":
		var models []map[string]string
		for i := range 12 {
			models = append(models, map[string]string{"id": fmt.Sprintf("demo/model-%02d", i)})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": models})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
