//go:build e2e

package desktop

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

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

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
	science.SupportDir = func() (string, error) { return filepath.Join(root, "support"), nil }
	if op != "" {
		result, err := macworkspace.AcceptanceControl(op, source)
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
	layout, err := macworkspace.UserLayout()
	if err != nil {
		panic(err)
	}
	go func() {
		var b [1]byte
		_, _ = owner.Read(b[:])
		owner.Close()
		if err := macworkspace.FinishTest(layout); err != nil {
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
		if _, err := macworkspace.CheckLocalURL(target, int(port)); err != nil {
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
		science.UseOfflineFeed(filepath.Join(root, "feed-checks"))
	} else if os.Getenv("CS_MANAGER_E2E_LIVE_FEED") != "1" {
		science.UseOfflineFeed("")
	}
	if os.Getenv("CS_MANAGER_E2E_COMPACT_DARK") == "1" {
		mygo.App.OnWindowCreated(func(win *mygo.Window) {
			win.SetSize(620, 444)
		})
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
