package desktop

import (
	"context"
	"runtime"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func (w *window) refresh() {
	old := w.path
	w.job(&w.homeTask, reading, "正在检查本机安装和版本…", func() (func(), error) {
		p := science.InstalledPath()
		var s science.State
		var err error
		if runtime.GOOS == "windows" {
			s, err = science.CheckWindows(context.Background(), "", func(step int, label string) {
				w.post(func() {
					w.setup.percent, w.homeTask.notice = step, label
				})
			})
		} else {
			s, err = science.LocalInstallState(p)
		}
		return func() {
			w.path, w.state, w.ready = p, s, err == nil
			if runtime.GOOS == "windows" {
				w.setup = installFlow{}
				w.selectDistro(s, old)
				if !w.resumeChecked && err == nil {
					w.resumeChecked = true
					if science.ShouldResume(s) {
						w.beginInstall()
					}
				}
			}
		}, err
	})
}
