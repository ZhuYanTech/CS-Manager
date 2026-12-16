//go:build e2e

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
)

type offlineAcceptanceTransport struct{}

func (offlineAcceptanceTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("official network disabled during local acceptance")
}

func init() {
	root := os.Getenv("CS_MANAGER_E2E_ROOT")
	if root == "" || !strings.HasPrefix(root, "/private/tmp/csm-e2e-") || filepath.Dir(root) != "/private/tmp" || filepath.Clean(root) != root ||
		os.Getenv("HOME") != filepath.Join(root, "home") || os.Getenv("MYGO_AUTOMATION") != filepath.Join(root, "manager.sock") {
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
	escapeSupportDir = func() (string, error) { return filepath.Join(root, "support"), nil }
	escapeInstalledPath = func() string { return source } // The builder still verifies the pinned source.
	if os.Getenv("CS_MANAGER_E2E_INSPECT_INSTALLED") != "1" {
		listMacApps = func() ([]mygo.InstalledApp, error) { return nil, nil }
		managerInitialPath = func() string { return filepath.Join(root, "uninstalled", "Claude Science.app") }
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
