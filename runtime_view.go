package main

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"
)

func shouldResume(s updateState) bool {
	return s.WSLPending != "" && (s.WSLStage == "available" || s.WSLStage == "distro")
}
func (w *window) selectDistro(s updateState, old string) {
	w.path = s.DetectedPath
	if slices.Contains(s.WSLLinux, old) {
		w.path = old
	}
	if s.WSLPending != "" {
		w.path = s.WSLPending
	}
	if s.WSLStage == "distro" && s.WSLPending == "" && !slices.Contains(s.WSLLinux, old) {
		w.path = defaultDistro
	} else if w.path == "" && len(s.WSLLinux) > 0 {
		w.path = s.WSLLinux[0]
	}
	w.syncDistro()
}
func (w *window) doWSL(action, name string) {

	w.job(&w.homeTask, changing, "正在核对 WSL2 环境…", func() (func(), error) {
		progress := func(text string) { w.post(func() { w.homeTask.notice = text }) }
		var msg string
		var err error
		switch action {

		case "cancel":
			err = savePending("")
			msg = "已取消后续准备，已安装的组件会保留。"
		case "launch":
			progress("正在打开工作区…")
			err = launchOriginal(name)
			msg = "请在浏览器中登录并选择项目。"
		case "stop":
			progress("正在停止 CS 并核对后台状态…")
			err = stopWindows(name)
		}
		s, checkErr := checkOfficial(context.Background(), "")
		if err == nil {
			err = checkErr
		}
		return func() {
			w.state, w.ready, w.homeTask.notice = s, checkErr == nil, msg
			w.selectDistro(s, name)
		}, err
	})
}

func serviceStatus(active *bool) string {
	if active == nil {
		return "无法确认后台状态，请刷新重试。"
	}
	if *active {
		return "后台运行中，关闭浏览器后仍会继续运行。"
	}
	return "后台已停止"
}

func (w *window) syncDistro() {
	w.state.DetectedPath = w.path
	if w.state.WSLStage == "available" || w.state.WSLStage == "distro" {
		w.state.WSLStage = "distro"
		if slices.Contains(w.state.WSLLinux, w.path) {
			w.state.WSLStage = "available"
		}
	}
	w.state.Installed = appIdentity{}
	w.state.Running = false
	for _, i := range w.state.WSL {
		if i.Distro == w.path {
			w.state.Installed.Version = i.Version
			w.state.Running = i.Running != nil && *i.Running
			break
		}
	}
}
func (w *window) distroPicker(c *ui.Context) {
	choose := len(w.state.WSLLinux) > 1 && w.state.WSLPending == ""
	if !choose && w.path == "" {
		return
	}
	ui.Row(c).Gap(8).MaxWidth(510).Children(func() {
		ui.Icon(c, desktopIcon).Size(16, 16).TextColor(c.Theme().Accent)
		if !choose {
			ui.Text(c, "WSL2 · "+w.path).SingleLine().MinWidth(0).Tooltip(w.path).TextColor(c.Theme().TextMuted)
			return
		}
		ui.Text(c, "WSL2").TextColor(c.Theme().TextMuted)
		if ui.Select(c.Key("wsl-distro"), &w.path, w.state.WSLLinux).Label("WSL2 发行版").Width(270).Tooltip(w.path).Disabled(w.homeTask.busy() || w.confirm != "").Changed() {
			w.homeTask = activity{}
			w.syncDistro()
		}
	})
}

func runtimeStatus(c *ui.Context, title, detail string) {
	ui.Row(c).Gap(8).MaxWidth(540).Children(func() {
		ui.Text(c, title).TextColor(c.Theme().TextMuted).SingleLine().Tooltip(title)
		if detail != "" {
			ui.Text(c, "·").TextColor(c.Theme().TextMuted)
			ui.Text(c, detail).SingleLine().MinWidth(0).TextColor(c.Theme().TextMuted).Role(ui.RoleStatus).Tooltip(detail)
		}
	})
}

func webLaunchButton(c *ui.Context, running, busy bool) ui.Element {
	label := "启动网页端"
	if running {
		label = "打开网页端"
	}
	return footerButton(c.Key("launch"), label, browserIcon, true).Disabled(busy)
}

func (w *window) wslView(c *ui.Context) {
	for _, current := range w.state.WSL {
		if current.Distro != w.path {
			continue
		}
		running := current.Running != nil && *current.Running
		busy := w.homeTask.busy()
		runtimeStatus(c, "已安装 CS "+current.Version, serviceStatus(current.Running))
		ui.Row(c).Gap(10).Children(func() {
			if current.Version == scienceVersion {
				webLaunchButton(c, running, busy).OnClick(func() { w.doWSL("launch", current.Distro) })
			}
			if running {
				footerButton(c.Key("stop"), "停止 CS 后台", stopIcon, false).Disabled(busy).OnClick(func() { w.confirm = "stop-wsl" })
			}
			footerButton(c.Key("check"), "刷新状态", reloadIcon, false).Disabled(busy).OnClick(w.refresh)
		})
		w.ask(c, "stop-wsl", "停止 "+current.Distro+" 中的 CS？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() { w.doWSL("stop", current.Distro) })
		return
	}
}
