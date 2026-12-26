package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

func lineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
}

var (
	desktopIcon = lineIcon(`<rect x="2" y="3.5" width="20" height="14" rx="2.5"/><path d="M8 21h8m-4-3.5V21"/>`)
	checkIcon   = lineIcon(`<path d="m5 12 4 4 10-10"/>`)
	packageIcon = lineIcon(`<path d="M12 2 21 7v10l-9 5-9-5V7L12 2ZM3 7l9 5 9-5m-9 5v10M7.5 4.5l9 5"/>`)
	modelIcon   = lineIcon(`<path d="m12 2 10 5-10 5L2 7l10-5Zm-10 10 10 5 10-5M2 17l10 5 10-5"/>`)
	browserIcon = lineIcon(`<circle cx="12" cy="12" r="9.5"/><ellipse cx="12" cy="12" rx="4.5" ry="9.5"/><path d="M3 12h18"/>`)
	playIcon    = lineIcon(`<path d="M6 4.5a1 1 0 0 1 1.5-1L20 11a1.1 1.1 0 0 1 0 2L7.5 20.5a1 1 0 0 1-1.5-1Z" fill="currentColor"/>`)
	stopIcon    = lineIcon(`<rect x="5" y="5" width="14" height="14" rx="2" fill="currentColor"/>`)
	reloadIcon  = lineIcon(`<path d="M20 4v6h-6M4 20v-6h6M4 9a8.5 8.5 0 0 1 14-3l2 4M20 15a8.5 8.5 0 0 1-14 3l-2-4"/>`)
)

var launcherColors = ui.ElementTransition{Colors: true, Duration: 140 * time.Millisecond}

func iconButton(c *ui.Context, label string, icon *ui.SVG, primary bool) ui.Element {
	makeButton := ui.Button
	if primary {
		makeButton = ui.PrimaryButton
	}
	return makeButton(c, "").Label(label).Gap(7).Transition(launcherColors).Children(func() {
		ui.Icon(c, icon).FontSize(c.Theme().Rem(1.08))
		ui.Text(c, label).SingleLine()
	})
}

func footerButton(c *ui.Context, label string, icon *ui.SVG, primary bool) ui.Element {
	return iconButton(c, label, icon, primary).Size(120, 35).Padding(0, 6).Shrink(0)
}

func (w *window) modeSelector(c *ui.Context) {
	t := c.Theme()
	mode := ui.SegmentedBase(c.Key("workspace-mode"), &w.workspaceMode, 2)
	mode.Track.Label("启动模式").Disabled(w.homeTask.busy()).Radius(9).Padding(3).Gap(2).
		Background(t.Text.Alpha(.075)).Children(func() {
		for i, label := range []string{officialWorkspace, localWorkspace} {
			item := mode.Segment(i).Label(label).Padding(6, 12).Radius(7).TextColor(t.TextMuted)
			if i == w.workspaceMode {
				item.Background(launchPaper(c)).TextColor(t.Accent).FontWeight(600).
					Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .14))
			} else if item.Hovered() {
				item.Background(t.SurfaceHover)
			}
			item.Transition(launcherColors).
				Children(func() { ui.Text(c, label).SingleLine() })
		}
	})
	if mode.Track.FillEqually().Width(212).Changed() {
		w.setMode(w.workspaceMode)
	}
}

func (w *window) setMode(mode int) {
	w.workspaceMode, w.homeTask = mode, activity{}
	if mode == localWorkspaceMode && w.path != "" {
		w.selectSource()
	}
}
