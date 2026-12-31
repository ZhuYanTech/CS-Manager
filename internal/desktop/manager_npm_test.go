package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/selfupdate"
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
	"github.com/egoist/mygo/ui"
)

func TestReleaseNotesLink(t *testing.T) {
	w := window{page: modelsPage}
	s := ui.NewTester(w.view, 620, 410)
	if err := s.Click("更新日志"); err != nil {
		t.Fatal(err)
	}
	if urls := s.OpenedURLs(); !slices.Equal(urls, []string{"https://github.com/ZhuYanTech/CS-Manager/releases"}) || w.managerTask.busy() {
		t.Fatalf("expected only the release notes page, got %v", urls)
	}
}

// Re-run the test executable as npm (or node.exe on Windows). This exercises
// the real command and argument handling without requiring Node or a registry.
func TestMain(m *testing.M) {
	if os.Getenv("CS_MANAGER_TEST_NPM") == "1" {
		exe, err := os.Executable()
		if err == nil && (filepath.Base(exe) == "node" || filepath.Base(exe) == "node.exe") && len(os.Args) > 1 &&
			os.Args[1] == filepath.Join(filepath.Dir(exe), selfupdate.PackageName, "bin", "cs-manager.js") {
			if len(os.Args) == 3 && os.Args[2] == "--version" {
				fmt.Println(os.Getenv("MOCK_LAUNCHER_VERSION"))
				os.Exit(0)
			}
			if len(os.Args) == 2 {
				fmt.Println("restarted")
				os.Exit(0)
			}
			os.Exit(2)
		}
		if err != nil || (filepath.Base(exe) != "npm" && filepath.Base(exe) != "node.exe") {
			os.Exit(2)
		}
		os.Exit(mockNPM(filepath.Dir(exe), os.Args[1:]))
	}
	data, err := os.ReadFile("../../VERSION")
	if err != nil {
		panic(err)
	}
	buildVersion = strings.TrimSpace(string(data))
	os.Exit(m.Run())
}

func mockNPM(dir string, args []string) int {
	if runtime.GOOS == "windows" {
		if len(args) == 0 || args[0] != filepath.Join(dir, "node_modules", "npm", "bin", "npm-cli.js") {
			return 2
		}
		args = args[1:]
	}
	switch {
	case slices.Equal(args, []string{"root", "--global"}):
		fmt.Println(dir)
	case slices.Equal(args, []string{"view", "@zhuyan-tech/cs-manager@latest", "version", "--json", "--registry=https://registry.npmjs.org"}):
		switch v := os.Getenv("MOCK_NPM_RELEASE"); v {
		case "stdout":
			fmt.Println(`{"error":{"code":"E404"}}`)
			return 1
		case "stderr":
			fmt.Fprintln(os.Stderr, "npm error code E404")
			return 1
		default:
			fmt.Printf("%q\n", v)
		}
	case len(args) > 0 && args[0] == "install":
		if err := os.WriteFile(filepath.Join(dir, "install.log"), []byte(strings.Join(args, "\n")), 0600); err != nil {
			return 2
		}
		if os.Getenv("MOCK_NPM_NO_CHANGE") != "1" {
			if err := writeMockPackage(dir, os.Getenv("MOCK_NPM_RELEASE")); err != nil {
				return 2
			}
		}
	default:
		return 2
	}
	return 0
}

func writeMockPackage(dir, version string) error {
	pkg := filepath.Join(dir, selfupdate.PackageName)
	if err := os.MkdirAll(pkg, 0700); err != nil {
		return err
	}
	data := fmt.Sprintf(`{"name":%q,"version":%q}`, selfupdate.PackageName, version)
	return os.WriteFile(filepath.Join(pkg, "package.json"), []byte(data), 0600)
}

func TestManagerNPM(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "npm")
	if runtime.GOOS == "windows" {
		bin = filepath.Join(dir, "node.exe")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CS_MANAGER_TEST_NPM", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("PATH", dir)
	t.Setenv("npm_config_offline", "true")
	t.Setenv("npm_config_prefix", dir)
	t.Setenv("MOCK_NPM_NO_CHANGE", "")
	if cmd := selfupdate.NPMCommand(t.Context(), "root", "--global"); cmd.Path != bin {
		t.Fatalf("refusing to invoke %q outside the test fixture", cmd.Path)
	}

	running := strings.TrimSpace(buildVersion)
	parts, err := versions.Parts(running)
	if err != nil {
		t.Fatal(err)
	}
	previous := fmt.Sprintf("%d.9.0", parts[0]+1)
	latest := fmt.Sprintf("%d.10.0", parts[0]+1)
	log := filepath.Join(dir, "install.log")
	if got, err := selfupdate.InstalledVersion(t.Context()); err != nil || got != "" {
		t.Fatalf("missing global package: %q, %v", got, err)
	}

	for _, response := range []string{"stdout", "stderr", "0.0.0-stage"} {
		t.Run("unpublished-"+response, func(t *testing.T) {
			t.Setenv("MOCK_NPM_RELEASE", response)
			_, err := selfupdate.LatestVersion(t.Context())
			if !errors.Is(err, selfupdate.ErrUnpublished) {
				t.Fatalf("expected unpublished package, got %v", err)
			}
			w := window{npmAvailable: true, npmLatest: latest}
			done, err := w.managerCheckError(err)
			if err != nil {
				t.Fatal(err)
			}
			done()
			if w.npmAvailable || w.npmLatest != "" || w.npmStatus != "npm 尚未提供此包，当前版本可继续使用。" {
				t.Fatalf("unexpected update state after E404: %q, %q, %v", w.npmLatest, w.npmStatus, w.npmAvailable)
			}
		})
	}

	for _, tc := range []struct{ name, global, release, expected string }{
		{"running-equal", "0.0.0", running, running},
		{"running-newer", "0.0.0", "0.0.0", "0.0.0"},
		{"global-equal", latest, latest, latest},
		{"global-newer", latest, previous, previous},
		{"release-changed", running, latest, previous},
		{"invalid-global", "invalid", latest, latest},
		{"invalid-release", running, "999.01.0", "999.01.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := writeMockPackage(dir, tc.global); err != nil {
				t.Fatal(err)
			}
			t.Setenv("MOCK_NPM_RELEASE", tc.release)
			if err := selfupdate.Upgrade(t.Context(), tc.expected, buildVersion); err == nil {
				t.Fatal("unexpected upgrade success")
			}
			if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected npm install: %v", err)
			}
		})
	}

	if err := writeMockPackage(dir, previous); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOCK_NPM_RELEASE", latest)
	t.Run("verify-after-install", func(t *testing.T) {
		t.Setenv("MOCK_NPM_NO_CHANGE", "1")
		if err := selfupdate.Upgrade(t.Context(), latest, buildVersion); err == nil || !strings.Contains(err.Error(), "核对更新后") {
			t.Fatalf("install exited successfully but did not update the package: %v", err)
		}
	})
	t.Run("upgrade", func(t *testing.T) {
		if err := selfupdate.Upgrade(t.Context(), latest, buildVersion); err != nil {
			t.Fatal(err)
		}
		want := "install\n--global\n--ignore-scripts\n--registry=https://registry.npmjs.org\n@zhuyan-tech/cs-manager@" + latest
		if got, err := os.ReadFile(log); err != nil || string(got) != want {
			t.Fatalf("unexpected install arguments: %q, %v", got, err)
		}
		if got, err := selfupdate.InstalledVersion(t.Context()); err != nil || got != latest {
			t.Fatalf("global package after install: %q, %v", got, err)
		}
	})

	t.Run("verify-running-version-before-restart", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			if err := os.WriteFile(filepath.Join(dir, "node"), data, 0700); err != nil {
				t.Fatal(err)
			}
		}
		launcher := filepath.Join(dir, selfupdate.PackageName, "bin", "cs-manager.js")
		if err := os.MkdirAll(filepath.Dir(launcher), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(launcher, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MOCK_LAUNCHER_VERSION", running)
		if _, err := selfupdate.VerifiedLaunch(t.Context(), latest); err == nil {
			t.Fatal("trusted the package version despite an old executable")
		}
		t.Setenv("MOCK_LAUNCHER_VERSION", latest)
		cmd, err := selfupdate.VerifiedLaunch(t.Context(), latest)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "restarted" {
			t.Fatalf("didn't run the verified launcher: %s %v", out, err)
		}
	})

	t.Run("startup-opt-out-and-manual-check", func(t *testing.T) {
		file := filepath.Join(dir, "preferences", "models.json")
		updates := make(chan func(), 1)
		newWindow := func() *window {
			return &window{library: modelLibrary{file: file}, post: func(fn func()) { updates <- fn }}
		}
		finish := func() {
			select {
			case done := <-updates:
				done()
			case <-time.After(10 * time.Second):
				t.Fatal("no completion")
			}
		}
		w := newWindow()
		w.checkManagerOnStartup()
		if !w.managerTask.busy() || !w.showUpdateStatus {
			t.Fatal("startup check disabled by default")
		}
		if err := w.setAutoCheck(false); err != nil {
			t.Fatal(err)
		}
		finish()
		if w.promptPending || w.showUpdateStatus {
			t.Fatal("prompted despite opt-out")
		}
		w = newWindow()
		w.checkManagerOnStartup()
		if w.managerTask.busy() || w.showUpdateStatus || !w.updatesOff {
			t.Fatal("unexpected startup query")
		}
		w.checkManager()
		finish()
		if !w.promptPending || w.restartVersion != latest {
			t.Fatal("manual check must offer restart")
		}
		if err := w.setAutoCheck(true); err != nil {
			t.Fatal(err)
		}
		w = newWindow()
		w.checkManagerOnStartup()
		finish()
		screen := ui.NewTester(w.updateIndicator, 550, 64)
		if !screen.HasText(w.npmStatus) || !w.promptPending {
			t.Fatalf("missing startup result: %v", screen.Texts())
		}
		screen.Advance(5 * time.Second)
		screen.Frame()
		if screen.HasText(w.npmStatus) || w.showUpdateStatus {
			t.Fatal("indicator did not hide")
		}
	})
}
