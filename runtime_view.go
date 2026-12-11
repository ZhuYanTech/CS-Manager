package main

import (
	"context"
	"github.com/egoist/mygo/ui"
	"slices"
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
	w.job("正在核对 WSL2 环境…", func() (func(), error) {
		progress := func(text string) { w.win.Update(func() { w.notice = text }) }
		var msg string
		var err error
		switch action {
		case "setup":
			msg, err = setupWindows(stage, name, progress)
		case "cancel":
			err = savePending("")
			msg = "已取消后续部署。"
		case "launch":
			progress("正在打开所选实例…")
			err = launchOriginal(name)
			msg = "浏览器已打开。请按页面提示登录并选择项目。"
		case "stop":
			progress("正在请求停止 CS 并核对后台状态…")
			err = stopWindows(name)
			msg = "CS 后台已停止。下次可在这里重新启动。"
		}
		s, checkErr := checkOfficial(context.Background(), "")
		return func() { w.state = s; w.selectDistro(s, name); w.ready = checkErr == nil; w.notice = msg }, firstErr(err, checkErr)
	})
}
func firstErr(action, refresh error) error {
	if action != nil {
		return action
	}
	return refresh
}
func (w *window) wslView(c *ui.Context) {
	s := w.state
	var version string
	var active *bool
	for _, i := range s.WSL {
		if i.Distro == w.path {
			version = i.Version
			active = i.Running
		}
	}
	card(c, "Claude Science · WSL2", func() {
		if len(s.WSLLinux) > 0 {
			ui.Select(c.Key("wsl-distro"), &w.path, s.WSLLinux).Label("WSL2 发行版").FillWidth().Disabled(w.busy || s.WSLPending != "")
		}
		setupLabel := "部署官方 CS"
		detail := ""
		switch {
		case version != "":
			ui.Text(c, "已安装 CS "+version)
			detail = "后台状态待确认"
			if active != nil {
				if *active {
					detail = "后台运行中 · 关闭浏览器后仍可继续运行。"
				} else {
					detail = "后台已停止 · 点击下方按钮启动并打开工作区。"
				}
			}
		case s.WSLStage == "restart":
			detail = "WSL 尚未就绪。请保存工作，重启 Windows 后打开 CS Manager，将继续之前的部署。"
		case s.WSLStage == "enable":
			setupLabel = "启用 WSL2 并部署 CS"
			detail = "WSL2 尚未就绪。Windows 会请求管理员授权；如需重启，安装进度会保留。"
		case s.WSLStage == "distro":
			setupLabel = "安装 Ubuntu 并部署 CS"
			detail = "尚未检测到可用的 WSL2 发行版，将安装 Ubuntu 24.04。首次运行可能需要创建 Linux 用户。"
		case s.WSLStage == "available":
			detail = "选定发行版中未识别到 CS。自动部署支持 Ubuntu 和 Debian。"
		}
		if detail != "" {
			ui.Text(c, detail).FillWidth()
		}
		if s.WSLPending != "" {
			ui.Text(c, "待完成的部署 · "+s.WSLPending)
			setupLabel = "继续部署"
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c, "刷新 WSL2").Disabled(w.busy).OnClick(w.refresh)
			if (version == "" || s.WSLPending != "") && s.WSLStage != "restart" && s.WSLStage != "" {
				ui.PrimaryButton(c, setupLabel).Disabled(w.busy || !w.ready).OnClick(func() { w.doWSL("setup", w.path) })
			}
			if s.WSLPending != "" {
				ui.Button(c, "取消部署").Disabled(w.busy).OnClick(func() { w.doWSL("cancel", w.path) })
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c, "在浏览器中打开 CS").Disabled(w.busy || version == "").OnClick(func() { w.doWSL("launch", w.path) })
			if active != nil && *active {
				ui.Button(c, "停止 CS 后台").Disabled(w.busy).OnClick(func() { w.confirm = "stop-wsl" })
			}
		})
		if w.confirm == "stop-wsl" {
			ui.Text(c, "停止可能中断本发行版内正在运行的 CS 任务。请先保存工作。").FillWidth()
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c, "返回").OnClick(func() { w.confirm = "" })
				ui.Button(c, "确认停止").OnClick(func() { w.doWSL("stop", w.path) })
			})
		}
	})
	card(c, "如何使用", func() {
		ui.Text(c, "安装后会打开默认浏览器。用有 Claude Science 访问权限的账户登录，在工作区选择项目。再次进入时点「在浏览器中打开 CS」。").FillWidth()
		ui.Text(c, "要结束服务，请先完成或保存任务，再点「停止 CS 后台」。").FillWidth()
	})
}
