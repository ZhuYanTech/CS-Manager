package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func (w *window) observeLauncher(win *mygo.Window) {
	done := make(chan struct{})
	win.OnClosed(func() { close(done) })
	win.OnFocus(func() { w.probeLauncher() })
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				win.Update(func() {
					if w.win != win || win.IsDestroyed() {
						return
					}
					// Only the official desktop process can leave a tray
					// shortcut locked while hidden. Web access stays available.
					if !w.state.DesktopRunning && (!win.IsVisible() || win.IsMinimized()) {
						return
					}
					w.probeLauncher()
				})
			}
		}
	}()
}

// Track the desktop and backend independently of any browser tabs.
func (w *window) probeLauncher() {
	if w.win == nil || w.probing || !w.ready || w.homeTask.busy() || w.page != homePage {
		return
	}
	w.probing = true
	win, path, builds, epoch := w.win, w.path, w.builds, w.generation
	s, local, prefs := w.state, w.workspace, w.saved
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		list, err := macProcessList()
		other := otherActiveBuild(builds, path, list)
		if err == nil {
			s.Running, s.DesktopRunning = processesAt(path, list)
			cli := filepath.Join(path, "Contents/Resources/bin/claude-science")
			seen := strings.Contains("\n"+list, "\n"+cli+"\n")
			if s.Installed.Official && (s.LocalRunning == nil || seen != *s.LocalRunning) {
				if id, e := identifyApp(path); e == nil && id == s.Installed {
					if active, e := instanceRunning(ctx, cli); e == nil {
						s.LocalRunning = &active
					}
				}
			}
			if s.LocalRunning != nil && *s.LocalRunning {
				s.Running = true
			}
			if l, e := userWorkspace(); e == nil {
				_, lockErr := os.Lstat(filepath.Join(l.home, ".claude-science", "operon.lock"))
				// A crash can leave the file behind even though the CLI is gone.
				seen, _ := processesAt(filepath.Join(l.builds, "current"), list)
				if (lockErr == nil) != local.Running || local.Unknown || local.Running && !seen {
					local, _ = inspectWorkspace(ctx, prefs)
				}
			}
		}
		win.Update(func() {
			w.probing = false
			if err != nil || w.homeTask.busy() || w.generation != epoch || w.path != path || w.win != win {
				return
			}
			w.state.Running, w.state.DesktopRunning, w.state.LocalRunning = s.Running, s.DesktopRunning, s.LocalRunning
			w.otherRunning, w.workspace = other, local
		})
	}()
}

func (w *window) appOpen() bool {
	if w.workspaceMode == localWorkspaceMode {
		return w.workspaces[localWorkspace] != nil
	}
	return w.state.DesktopRunning
}

func (w *window) backendRunning() bool {
	if w.workspaceMode == localWorkspaceMode {
		return w.workspace.Running
	}
	return w.state.LocalRunning != nil && *w.state.LocalRunning && w.otherRunning == ""
}
