package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

func (w *window) refresh() {
	old := w.path
	w.job(&w.homeTask, reading, "正在检查本机安装和版本…", func() (func(), error) {
		p := installedPath()
		s, err := localInstallState(p)
		return func() {
			w.path, w.state, w.ready = p, s, err == nil
			if runtime.GOOS == "windows" {
				w.selectDistro(s, old)
				if !w.resumeChecked && err == nil {
					w.resumeChecked = true
					if shouldResume(s) {
						w.beginInstall()
					}
				}
			}
		}, err
	})
}

func (w *window) homeHeader(c *ui.Context, label string) {
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		heading(c, homePage)
		ui.Button(c.Key("check"), label).Disabled(w.homeTask.busy()).OnClick(w.refresh)
	})
	w.homeTask.feedback(c)
}

// A single summary pairs the current state with the action it permits.
func summary(c *ui.Context, title, detail string, actions func()) {
	ui.Row(c).FillWidth().Padding(18).Gap(12).Radius(12).Background(c.Theme().Surface).Children(func() {
		ui.Column(c).Grow(1).Gap(6).Children(func() {
			ui.Text(c, title).FillWidth().FontSize(17).Bold()
			if detail != "" {
				ui.Text(c, detail).FillWidth().LineHeight(1.4)
			}
		})
		if actions != nil {
			actions()
		}
	})
}

func detailRow(c *ui.Context, label, value string, action func()) {
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, label).Width(76).TextColor(c.Theme().TextMuted)
		ui.Text(c, value).Grow(1).Selectable().LineHeight(1.4)
		if action != nil {
			action()
		}
	})
}
