package desktop

import "github.com/egoist/mygo/ui"

func (w *window) openSettings() {
	w.cancelModelCheck()
	w.page = modelsPage
}
func (w *window) backHome() {
	w.page = homePage
	w.onModeSelected()
}

// Scale the spacing before controls start competing for height. On a small
// display the title bar can use part of the requested window height.
func settingsGap(c *ui.Context) float32 {
	_, h := c.Size()
	return min(15, max(6, 6+(h-410)/14))
}

func (w *window) settings(c *ui.Context) {
	gap := settingsGap(c)
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Column(c.Key("configuration")).Fill().MaxWidth(824).MaxHeight(514).
			Padding(0, gap+9, gap+3, gap+9).Gap(gap + 2).Children(func() {
			launchGroup(c.Key("model-card")).Grow(1).Padding(gap+3, gap+8).Gap(gap + 2).Children(func() { w.modelView(c) })
			w.about(c)
		})
	})
}

// Fine orbital curves distinguish preferences from the two launcher themes.
var settingsOrbits = ui.MustParsePath(`M-90 40 C140 270 365 -224 780 60 M-90 50 C140 285 363 -206 780 72
M-90 60 C140 300 361 -188 780 84 M-90 70 C140 315 359 -170 780 96
M-100 385 C164 182 432 694 770 302 M-100 396 C164 198 432 711 770 314
M-100 407 C164 214 432 728 770 326 M-100 418 C164 230 432 745 770 338`)
