package main

import "runtime"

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
