package main

import (
	"context"
	"github.com/egoist/mygo/ui"
	"strings"
)

func (w *window) doLinux(action string) {
	p, v := w.path, w.state.Latest
	label := "正在核对 CS 服务状态…"
	if action == "install" {
		label = "正在检查依赖、下载并校验官方 CS…"
	}
	w.job(label, func() (func(), error) {
		var err error
		var msg string
		switch action {
		case "install":
			_, err = installOfficial(context.Background(), p, v)
			msg = "已安装官方 CS " + v + "，可以启动工作区。"
		case "stop":
			err = linuxAction(action, p)
			msg = "已确认 CS 后台停止。"
		case "launch":
			err = linuxAction(action, p)
			msg = "已请求打开默认浏览器，请在页面中登录并选择项目。"
		case "deps":
			err = linuxAction(action, p)
			msg = "运行依赖已就绪。"
		case "start":
			err = linuxAction(action, p)
			msg = "CS 后台已启动。"
		}
		next := installedPath()
		s, checkErr := checkOfficial(context.Background(), next)
		return func() { w.state = s; w.path = next; w.ready = checkErr == nil; w.notice = msg }, firstErr(err, checkErr)
	})
}
func (w *window) linuxView(c *ui.Context) {
	s := w.state
	h := s.Linux
	if h == nil {
		ui.Text(c, "正在检测 Linux 环境…")
		return
	}
	card(c, h.Distro, func() {
		if w.path == "" {
			ui.Text(c, "尚未安装 Claude Science")
		} else {
			ui.Text(c, "本机 CS   "+s.Installed.Version).Bold()
			ui.Text(c, w.path).FontSize(12)
		}
		if s.Latest != "" {
			ui.Text(c, "官方最新版本   "+s.Latest)
		}
		if h.SandboxIssue != "" {
			ui.Text(c, h.SandboxIssue).FillWidth()
		}
		if h.RuntimeError != "" {
			ui.Text(c, h.RuntimeError).FillWidth()
		}
		if len(h.Missing) > 0 {
			ui.Text(c, "需要安装或升级："+strings.Join(h.Missing, "、")).FillWidth()
			if h.ID == "ubuntu" || h.ID == "debian" {
				ui.Button(c, "安装系统依赖").Disabled(w.busy).OnClick(func() { w.doLinux("deps") })
			} else {
				ui.Text(c, "请通过本发行版的包管理器安装上述依赖，再刷新状态。").FillWidth()
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c, "刷新状态").Disabled(w.busy).OnClick(w.refresh)
			if s.ChannelAvailable {
				label := "安装官方 CS"
				if w.path != "" {
					label = "更新官方 CS"
				}
				ui.PrimaryButton(c, label).Disabled(w.busy || !w.ready || !s.Available || s.Running || (w.path != "" && h.Active == nil)).OnClick(func() { w.confirm = "linux-install" })
			}
		})
		if w.confirm == "linux-install" {
			ui.Text(c, "将从官方发布源下载到当前用户的 CS Manager 目录，核验 SHA-256。缺少系统依赖时会单独申请授权。").FillWidth()
			w.linuxConfirm(c, "install")
		}
	})
	card(c, "科研工作区", func() {
		status := "后台状态待确认"
		if h.Active != nil {
			if *h.Active {
				status = "后台运行中"
			} else {
				status = "后台已停止"
			}
		}
		if w.path != "" {
			ui.Text(c, status)
		}
		if h.Desktop {
			ui.Text(c, "启动后会在默认浏览器打开工作区。按页面提示登录，选择项目。关闭浏览器后后台仍可能运行。").FillWidth()
		} else {
			ui.Text(c, "当前没有图形桌面。可以只启动后台，并用 cs-manager stop 停止服务。").FillWidth()
		}
		ui.Row(c).Gap(8).Children(func() {
			a, l := "start", "启动后台"
			if h.Desktop {
				a, l = "launch", "打开浏览器工作区"
			}
			ui.PrimaryButton(c, l).Disabled(w.busy || w.path == "" || h.Active == nil || h.SandboxIssue != "" || len(h.Missing) > 0).OnClick(func() { w.doLinux(a) })
			ui.Button(c, "停止 CS 后台").Disabled(w.busy || h.Active == nil || !*h.Active).OnClick(func() { w.confirm = "linux-stop" })
		})
		if w.confirm == "linux-stop" {
			ui.Text(c, "停止服务可能中断任务，请先保存工作。").FillWidth()
			w.linuxConfirm(c, "stop")
		}
	})
}
func (w *window) linuxConfirm(c *ui.Context, action string) {
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c, "返回").OnClick(func() { w.confirm = "" })
		ui.Button(c, "确认执行").OnClick(func() { w.doLinux(action) })
	})
}
