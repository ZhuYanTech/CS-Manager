package desktop

import (
	"errors"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestInventoryUsesVerifiedBundlePaths(t *testing.T) {
	const bundle = "com.anthropic.claudescience"
	const first = "/Applications/Claude Science.app"
	const second = "/Users/test/Applications/CS older.app"
	const third = "/Applications/Another.app"
	apps := []mygo.InstalledApp{{ID: bundle, Path: second}, {ID: bundle, Path: first}, {ID: bundle, Path: first}, {ID: bundle, Path: "/Applications/.cs-manager-backups/Backup.app"}, {ID: bundle, Path: "/Applications/Local.app"}, {ID: bundle, Path: "/Applications/Broken.app"}, {ID: "something.else", Path: "/Applications/Other.app"}}
	seen := map[string]int{}
	builds := installedBuilds(apps, []string{third, second}, func(path string) (science.Identity, error) {
		seen[path]++
		switch path {
		case first, third:
			return science.PinnedSource(), nil
		case second:
			return science.Identity{Version: "0.1.9", Official: true}, nil
		case "/Applications/Local.app":
			return science.Identity{Version: "0.1.99"}, nil
		case "/Applications/Broken.app":
			return science.Identity{}, errors.New("bad signature")
		default:
			t.Errorf("unexpected path %s", path)
			return science.Identity{}, errors.New("unexpected")
		}
	})
	if len(builds) != 3 || builds[2].path != second || seen[first] != 1 || seen[second] != 1 {
		t.Fatalf("scan=%v inspected=%v", builds, seen)
	}
	w := window{path: first, macLauncher: macLauncher{builds: builds}}
	labels := w.buildLabels()
	if labels[0] == labels[1] || labels[2] != "0.1.9" || w.selectedBuild() != 1 {
		t.Fatalf("ambiguous versions %v", labels)
	}
	list := first + "/Contents/Resources/bin/claude-science\n" + second + "/Contents/MacOS/ClaudeScience\n"
	if any, desktop := science.ProcessesAt(first, list); !any || desktop {
		t.Fatal("daemon alone is not an APP")
	}
	if _, desktop := science.ProcessesAt(second, list); !desktop {
		t.Fatal("exact desktop not detected")
	}
	if otherActiveBuild(builds, first, list) != second {
		t.Fatal("conflicting version missed")
	}
	if any, _ := science.ProcessesAt(first, strings.ReplaceAll(list, first, first+"-other")); any {
		t.Fatal("prefix matched different bundle")
	}
}

func TestBrowserRemainsAvailableWhileRunning(t *testing.T) {
	const path = "/Applications/Claude Science.app"
	p := macworkspace.Prefs{Base: "http://127.0.0.1:3000", Model: "test-model"}
	running := true
	for _, mode := range []int{officialWorkspaceMode, localWorkspaceMode} {
		w := window{ready: true, path: path, workspaceMode: mode, page: homePage, draft: p, saved: p,
			state:     science.State{Installed: science.PinnedSource(), DetectedPath: path, LocalRunning: &running},
			workspace: macworkspace.State{Running: true, Configured: true}}
		screen := ui.NewTester(w.view, 690, 448)
		for _, app := range []bool{false, true, false} {
			w.state.DesktopRunning = mode == officialWorkspaceMode && app
			w.workspaces = nil
			if mode == localWorkspaceMode && app {
				w.workspaces = map[string]*mygo.Window{localWorkspace: new(mygo.Window)}
			}
			appLabel := "启动 APP"
			if app {
				appLabel = "APP 运行中"
			}
			if app && mode == localWorkspaceMode {
				appLabel = "返回 APP"
			}
			for _, op := range []operation{idle, changing, idle} {
				w.homeTask.operation = op
				screen.Frame()
				for label, disabled := range map[string]bool{appLabel: app && mode == officialWorkspaceMode || op != idle, "打开网页端": op != idle} {
					a, ok := screen.AccessByRole(ui.RoleButton, label)
					if !ok || a.Disabled != disabled || a.Offscreen {
						t.Fatalf("mode=%d app=%t op=%d %s disabled=%t found=%t", mode, app, op, label, a.Disabled, ok)
					}
				}
			}
		}
	}
}

func TestMissingInstallAndUpgradePrompt(t *testing.T) {
	w := window{page: homePage, ready: true}
	screen := ui.NewTester(w.view, 690, 448)
	for _, name := range []string{"启动 APP", "启动网页端"} {
		_, ok := screen.AccessByRole(ui.RoleButton, name)
		if ok {
			t.Fatalf("offered %s without installation", name)
		}
	}
	if a, ok := screen.AccessByRole(ui.RoleButton, "一键安装"); !ok || a.Disabled {
		t.Fatal("missing install action")
	}
	w.state = science.State{Installed: science.Identity{Official: true, Version: "0.1.75"}, DetectedPath: "/Applications/CS.app"}
	w.state.SetLatestMacRelease("0.1.76")
	screen.Frame()
	if err := screen.Click("一键更新"); err != nil || w.confirm != "install" {
		t.Fatal("missing explicit upgrade confirmation")
	}
	screen.Key(0, ui.KeyEscape)
	w.state.Installed = science.PinnedSource()
	w.state.SetLatestMacRelease("0.1.76")
	screen.Frame()
	if screen.HasText("一键更新") || !screen.HasText("启动 APP") {
		t.Fatal("unexpected upgrade at current version")
	}
}
