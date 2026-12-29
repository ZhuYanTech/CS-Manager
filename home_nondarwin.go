//go:build !darwin

package main

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type macLauncher struct{}

func (w *window) observeLauncher(*mygo.Window) {}

func (w *window) launchMenu(menuAction) []*mygo.MenuItem { return nil }

func (w *window) checkHome() { w.refresh() }

func (w *window) modelLaunchAction(*ui.Context, modelPrefs) {}

func launchWorkspaceOnOpen([]string) bool { return false }
func (w *window) launchRequested()        {}

func (w *window) refreshOnOpen() { w.refresh() }

func (w *window) platformView(c *ui.Context) { w.sidebarView(c) }

func (w *window) home(c *ui.Context) {
	if runtime.GOOS == "windows" {
		w.wslView(c)
	} else {
		w.linuxView(c)
	}
}

func (w *window) applyPreferred()        {}
func (w *window) syncCatalog(modelPrefs) {}
