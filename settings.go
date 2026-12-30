package main

import "github.com/egoist/mygo/ui"

func (w *window) openSettings() {
	w.cancelModelCheck()
	w.page = modelsPage
}
func (w *window) backHome() {
	w.page = homePage
	w.onModeSelected()
}

func (w *window) settings(c *ui.Context) {
	ui.Column(c.Key("configuration")).Fill().AlignItems(ui.Center).Children(func() {
		settingsBackdrop(c)
		ui.Row(c).FillWidth().MaxWidth(780).Padding(14, 20, 12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "系统配置").FontSize(21).Bold().Role(ui.RoleHeading)
			ui.Spacer(c)
			iconButton(c.Key("back-home"), "返回首页", backIcon, false).Disabled(w.confirm != "" || w.modelTask.operation == changing).OnClick(w.backHome)
		})
		ui.Scroll(c.Key("settings-scroll")).Fill().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(780).AlignSelf(ui.Center).Padding(0, 18, 16).Gap(12).Children(func() {
				launchGroup(c.Key("model-card")).Padding(14, 16).Gap(10).Children(func() { w.modelView(c) })
				w.about(c)
			})
		})
	})
}

// Fine orbital curves distinguish preferences from the two launcher themes.
var settingsOrbits = ui.MustParsePath(`M-90 40 C140 270 365 -224 780 60 M-90 50 C140 285 363 -206 780 72
M-90 60 C140 300 361 -188 780 84 M-90 70 C140 315 359 -170 780 96
M-100 385 C164 182 432 694 770 302 M-100 396 C164 198 432 711 770 314
M-100 407 C164 214 432 728 770 326 M-100 418 C164 230 432 745 770 338`)

func settingsBackdrop(c *ui.Context) {
	from, to, ink := ui.Hex("#E0E8F9"), ui.Hex("#F3DFD5"), ui.Hex("#766995")
	if c.Theme().Dark {
		from, to, ink = ui.Hex("#242D40"), ui.Hex("#392A35"), ui.Hex("#BBB3DE")
	}
	ui.Box(c).Key("settings-bg").Absolute().Left(0).Top(0).Fill().ZIndex(-1).PassThrough().
		LinearGradient(ui.LinearGradient{Angle: 135, From: from, To: to}).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Transform(ui.Scaling(r.W/700, r.H/450).Then(ui.Translation(r.X, r.Y)), 0, 0, func() { p.StrokePath(settingsOrbits, 1.1, ink.Alpha(.2)) })
	})
}
