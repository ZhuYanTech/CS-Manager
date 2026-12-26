//go:build e2e

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

type offlineAcceptanceTransport struct{}

func (offlineAcceptanceTransport) RoundTrip(*http.Request) (*http.Response, error) {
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
	if os.Getenv("CS_MANAGER_E2E_ENTRIES") == "1" {
		// Intercept only the OS handoff. The native daemon issues real links,
		// but no login link reaches the user's browser or the test report.
		seen := make(map[[32]byte]bool)
		openExternal = func(target string) error {
			u, err := url.Parse(target)
			if err != nil || u.Scheme != "http" || u.Port() == "" || u.Query().Get("nonce") == "" {
				return errors.New("invalid test destination")
			}
			switch u.Hostname() {
			case "localhost", "127.0.0.1", "::1":
			default:
				return errors.New("non-loopback test destination")
			}
			id := sha256.Sum256([]byte(u.Query().Get("nonce")))
			if seen[id] {
				return errors.New("repeated test link")
			}
			seen[id] = true
			return os.WriteFile(filepath.Join(root, "browser-handoff"), []byte(fmt.Sprintf("%d %s", len(seen), u.Port())), 0600)
		}
	}
	if os.Getenv("CS_MANAGER_E2E_LIVE_FEED") != "1" {
		releaseHTTP.Transport = offlineAcceptanceTransport{}
	}
	if os.Getenv("CS_MANAGER_E2E_COMPACT_DARK") == "1" {
		mygo.Theme.SetSource(mygo.ThemeDark)
		mygo.App.OnWindowCreated(func(win *mygo.Window) {
			win.SetSize(690, 480)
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
