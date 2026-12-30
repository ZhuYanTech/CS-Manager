package main

import (
	_ "embed"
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

type launchSpacing struct {
	inset, section, pad, gap, bar float32
}

func spacing(c *ui.Context) launchSpacing {
	_, height := c.Size()
	switch {
	case height < 490:
		return launchSpacing{16, 9, 10, 6, 10}
	case height < 540:
		return launchSpacing{20, 12, 12, 8, 12}
	default:
		return launchSpacing{24, 18, 17, 13, 15}
	}
}

func launchPaper(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#252B33").Alpha(.94)
	}
	return ui.Hex("#FFFFFF").Alpha(.88)
}

func launchGroup(c *ui.Context) ui.Element {
	return ui.Column(c).FillWidth().Radius(12).Background(launchPaper(c)).
		Border(1, c.Theme().Border.Alpha(0.82)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.035))
}

var settingsIcon = lineIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M9.5 4.2 10 2h4l.5 2.2 2.1 1.2 2.2-.6 2 3.4-1.6 1.7v4.2l1.6 1.7-2 3.4-2.2-.6-2.1 1.2L14 22h-4l-.5-2.2-2.1-1.2-2.2.6-2-3.4 1.6-1.7V9.9L3.2 8.2l2-3.4 2.2.6Z"/>`)

func (w *window) launchToolbar(c *ui.Context, sp launchSpacing) {
	ui.Row(c).FillWidth().Padding(sp.bar, sp.inset).Children(func() {
		ui.Box(c).Width(36)
		ui.Spacer(c)
		w.modeSelector(c)
		ui.Spacer(c)
		ui.Button(c.Key("settings"), "").Label("设置").Tooltip("设置").Padding(0).Justify(ui.Center).AlignItems(ui.Center).Size(36, 36).Radius(10).Background(launchPaper(c)).Children(func() {
			ui.Icon(c, settingsIcon).Size(20, 20)
		}).Disabled(w.setup.active).OnClick(w.openSettings)
	})
}

func (w *window) launchFrame(c *ui.Context, body func(launchSpacing)) {
	sp := spacing(c)
	custom := w.workspaceMode == localWorkspaceMode
	accent := ui.Hex("#4C539A")
	if custom {
		accent = ui.Hex("#176959")
	}
	if c.Theme().Dark {
		accent = ui.Hex("#BAC0FC")
		if custom {
			accent = ui.Hex("#8BD9B9")
		}
	}
	c.SetTheme(c.Theme().WithAccent(accent))
	ui.Column(c).Fill().AlignItems(ui.Center).Children(func() {
		launcherBackdrop(c, custom)
		w.launchToolbar(c, sp)
		ui.Scroll(c.Key("home-content")).Grow(1).FillWidth().Children(func() {
			ui.Column(c.Key("launcher")).FillWidth().MaxWidth(660).AlignSelf(ui.Center).Padding(8, sp.inset).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Image(c, managerIcon).Size(76, 76)
				ui.Text(c, "Claude Science").FontSize(27).FontWeight(700).Role(ui.RoleHeading)
				body(sp)
			})
		})
		if !custom && !w.setup.active && !w.setup.succeeded {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "Claude Science "+scienceVersion+" 是最后一个独立版本").TextColor(c.Theme().TextMuted).FontSize(13)
				ui.Button(c.Key("open-claude"), "启动 Claude").Disabled(w.homeTask.busy()).OnClick(w.openClaudeDesktop)
			})
		}
		ui.Column(c).Height(33).Justify(ui.Center).Children(func() { w.updateIndicator(c) })
		w.confetti(c)
	})
}
