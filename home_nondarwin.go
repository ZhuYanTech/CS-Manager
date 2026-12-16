//go:build !darwin

package main

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type macLauncher struct{}

func (w *window) observeLauncher(*mygo.Window) {}

func launchWorkspaceOnOpen([]string) bool { return false }

func (w *window) refreshOnOpen() { w.refresh() }

func (w *window) platformView(c *ui.Context) { w.sidebarView(c) }

func (w *window) home(c *ui.Context) {
	if runtime.GOOS == "windows" {
		w.wslView(c)
	} else {
		w.linuxView(c)
	}
}
