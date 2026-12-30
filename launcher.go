package main

import (
	_ "embed"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	localWorkspace    = "自定义模式"
	officialWorkspace = "原生模式"

	officialWorkspaceMode = 0
	localWorkspaceMode    = 1
)

//go:embed resources/icon.png
var managerIconPNG []byte

var managerIcon, _ = ui.DecodeBitmap(managerIconPNG)

// Original ic08 PNG from the official 0.1.76 macOS application's electron.icns.
//
//go:embed resources/science.png
var scienceIconPNG []byte

var scienceBitmap, _ = ui.DecodeBitmap(scienceIconPNG)

type launchSpacing struct {
	inset, pad, gap, bar float32
}

func spacing(c *ui.Context) launchSpacing {
	_, height := c.Size()
	scale := min(float32(1), max(float32(0), (height-445)/125))
	return launchSpacing{16 + 8*scale, 10 + 7*scale, 6 + 7*scale, 10 + 5*scale}
}

func launchPaper(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return c.Theme().SurfaceHover.Alpha(.94)
	}
	return ui.Hex("#FFFFFF").Alpha(.88)
}

func launchGroup(c *ui.Context) ui.Element {
	return ui.Column(c).FillWidth().Radius(12).Background(launchPaper(c)).
		Border(1, c.Theme().Border.Alpha(0.82)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.035))
}

var settingsIcon = lineIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M9.5 4.2 10 2h4l.5 2.2 2.1 1.2 2.2-.6 2 3.4-1.6 1.7v4.2l1.6 1.7-2 3.4-2.2-.6-2.1 1.2L14 22h-4l-.5-2.2-2.1-1.2-2.2.6-2-3.4 1.6-1.7V9.9L3.2 8.2l2-3.4 2.2.6Z"/>`)

var launchInfoIcon = lineIcon(`<circle cx="12" cy="12" r="9"/><path d="M11 11h1v5h1m-1-9v.5"/>`)

type launchPart string

// Carry shared content to its next position instead of drawing two copies
// of the title and controls as the model picker appears or disappears.
func sharedPart(id launchPart) ui.ElementTransition {
	return ui.ElementTransition{Match: id, Fly: true, Colors: true, Duration: pageDuration, Ease: ui.EaseOut}
}

func (w *window) launchFrame(c *ui.Context, body func(launchSpacing)) {
	sp := spacing(c)
	custom := w.workspaceMode == localWorkspaceMode
	_, height := c.Size()
	// Center the content between the toolbar and a stable footer. Only the
	// illustration grows; the two launch targets keep the same hit area.
	size := min(float32(116), max(float32(76), (height-410)*.23+80))
	ui.Column(c).Fill().AlignItems(ui.Center).Children(func() {
		ui.Column(c.Key("launcher")).FillWidth().Grow(1).MinHeight(0).MaxWidth(690).
			Justify(ui.Center).AlignItems(ui.Center).Padding(0, sp.inset).Gap(sp.gap + 1).Children(func() {
			icon := scienceBitmap
			if custom {
				icon = managerIcon
			}
			ui.Image(c, icon).Size(size, size).Transition(sharedPart("logo"))
			face := "Georgia"
			if runtime.GOOS == "linux" {
				face = "DejaVu Serif"
			}
			ui.Text(c, "Claude Science").Font(face).FontSize(30).LetterSpacing(-.7).FontWeight(600).Role(ui.RoleHeading).Transition(sharedPart("title"))
			body(sp)
		})
		ui.Column(c.Key("launcher-footer")).FillWidth().AlignItems(ui.Center).Padding(0, sp.inset, sp.bar+4).Gap(5).Children(func() {
			ui.Row(c).Height(18).MaxWidth(570).Gap(12).Children(func() {
				if w.feedbackText != "" {
					w.feedbackLine(c)
				}
				w.updateIndicator(c)
			})
			ui.Row(c).Gap(6).MinHeight(19).MaxWidth(600).AlignItems(ui.Center).Children(func() {
				if w.ready && w.state.scienceReady() && !w.setup.active && !w.setup.succeeded {
					w.modeHint(c)
				}
			})
		})
		w.confetti(c)
	})
}

var launcherMessageMotion = ui.ContentTransition{Animation: &ui.Animation{Duration: 140 * time.Millisecond}}

func (w *window) launchMessage(c *ui.Context, detail string) {
	t := c.Theme()
	color, role := t.TextMuted, ui.RoleStatus
	if w.homeTask.notice != "" {
		detail = w.homeTask.notice
		color = t.Text
		if w.homeTask.failed {
			color, role = t.Danger.Mix(t.Text, .2), ui.RoleAlert
		}
	}
	if detail == "" {
		return
	}
	if w.homeTask.busy() {
		ui.Spinner(c).Size(14, 14).Shrink(0)
	} else {
		ui.Icon(c, launchInfoIcon).Size(15, 15).Shrink(0).TextColor(color)
	}
	ui.Text(c.Key("launcher-message"), detail).Role(role).TextColor(color).MinWidth(0).MaxLines(2).
		FontSize(13).Tooltip(detail).ContentTransition(launcherMessageMotion)
}
