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
	if w.path == "" && len(s.WSLLinux) > 0 {
		w.path = s.WSLLinux[0]
	}
}
func (w *window) doWSL(action, name string) {
	stage := w.state.WSLStage
	w.job(&w.homeTask, changing, "正在核对 WSL2 环境…", func() (func(), error) {
		progress := func(text string) { w.post(func() { w.homeTask.notice = text }) }
		var msg string
		var err error
		switch action {
		case "setup":
			msg, err = setupWindows(stage, name, progress)
		case "cancel":
			err = savePending("")
			msg = "已取消后续部署。"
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

func (w *window) wslView(c *ui.Context) {
	w.homeHeader(c, "刷新 WSL2")
	s := w.state
	busy := w.homeTask.busy()
	if !w.ready && s.WSLStage == "" {
		return
	}
	if len(s.WSLLinux) > 1 && s.WSLPending == "" {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, "WSL2 发行版").TextColor(c.Theme().TextMuted)
			if ui.Select(c.Key("wsl-distro"), &w.path, s.WSLLinux).Label("WSL2 发行版").Grow(1).Disabled(busy || w.confirm != "").Changed() {
				w.homeTask = activity{}
			}
		})
	} else if w.path != "" {
		detailRow(c, "WSL2 发行版", w.path, nil)
	}
	var current runtimeInstall
	for _, i := range s.WSL {
		if i.Distro == w.path {
			current = i
			break
		}
	}
	if current.Version != "" && s.WSLPending == "" {
		summary(c, "已安装 CS "+current.Version, serviceStatus(current.Running), func() {
			ui.PrimaryButton(c.Key("launch"), "在浏览器中打开 CS").Disabled(busy).OnClick(func() { w.doWSL("launch", current.Distro) })
		})
		w.portableControls(c, current.Distro, true)
		if current.Running != nil && *current.Running {
			ui.Button(c.Key("stop"), "停止 CS 后台").AlignSelf(ui.End).Disabled(busy).OnClick(func() { w.confirm = "stop-wsl" })
			w.ask(c, "stop-wsl", "停止 "+current.Distro+" 中的 CS？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() { w.doWSL("stop", current.Distro) })
		}
		return
	}
	w.portableControls(c, w.path, false)
	title, detail, label := "尚未安装", "自动部署支持 Ubuntu 和 Debian。", "部署官方 CS"
	switch s.WSLStage {
	case "restart":
		title, detail, label = "需要重启 Windows", "请保存工作并重启，再打开 CS Manager 继续部署。", ""
	case "enable":
		title, detail, label = "需要启用 WSL2", "Windows 将请求管理员授权。如需重启，部署进度会保留。", "启用 WSL2 并部署 CS"
	case "distro":
		title, detail, label = "需要 WSL2 发行版", "将安装 Ubuntu 24.04。首次启动时可能需要创建 Linux 用户。", "安装 Ubuntu 并部署 CS"
	case "available":
		if s.WSLPending != "" {
			title, detail = "部署尚未完成", "可从上次保存的步骤继续。"
		}
	default:
		return
	}
	if s.WSLPending != "" && label != "" {
		label = "继续部署"
	}
	summary(c, title, detail, func() {
		if label != "" && w.ready {
			ui.PrimaryButton(c.Key("setup"), label).Disabled(busy).OnClick(func() { w.doWSL("setup", w.path) })
		}
	})
	if s.WSLPending != "" {
		ui.Button(c.Key("cancel"), "取消部署").AlignSelf(ui.End).Disabled(busy).OnClick(func() { w.doWSL("cancel", w.path) })
	}
}
