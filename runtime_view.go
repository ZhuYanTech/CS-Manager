package main

import "github.com/egoist/mygo/ui"

func (w *window) wslView(c *ui.Context) {
	card(c, "Claude Science · WSL2", func() {
		names := make([]string, 0, len(w.state.WSL))
		var version string
		status := "后台状态待确认"
		for _, i := range w.state.WSL {
			names = append(names, i.Distro)
			if i.Distro == w.path {
				version = i.Version
				if i.Running != nil {
					if *i.Running {
						status = "后台运行中"
					} else {
						status = "后台已停止"
					}
				}
			}
		}
		if len(names) > 0 {
			ui.Select(c.Key("wsl-distro"), &w.path, names).Label("WSL2 发行版").FillWidth().Disabled(w.busy)
			ui.Text(c, "已安装 CS "+version)
			ui.Text(c, status).FontSize(12)
		} else if w.ready {
			ui.Text(c, "未检测到已安装 CS 的 WSL2 发行版。请在发行版内安装官方 Linux CLI 后刷新。").FillWidth()
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c, "刷新 WSL2").Disabled(w.busy).OnClick(w.refresh)
			ui.PrimaryButton(c, "在浏览器中打开 CS").Disabled(w.busy || version == "").OnClick(func() {
				name := w.path
				w.job("正在打开 "+name+" 中的 CS…", func() (func(), error) {
					err := launchOriginal(name)
					if err != nil {
						return nil, err
					}
					return func() {
						w.notice = "已在 Windows 浏览器中打开 CS"
						for i := range w.state.WSL {
							if w.state.WSL[i].Distro == name {
								active := true
								w.state.WSL[i].Running = &active
							}
						}
					}, nil
				})
			})
		})
	})
}
