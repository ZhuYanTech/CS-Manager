package main

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (w *window) doLinux(action string) {
	p, v := w.path, w.state.Latest
	label := "正在核对 CS 服务状态…"
	switch action {
	case "install":
		label = "正在检查依赖、下载并校验官方 CS…"
	case "deps":
		label = "正在安装系统依赖…"
	case "stop":
		label = "正在停止 CS 后台…"
	case "launch", "start":
		label = "正在启动 CS…"
	}
	w.job(&w.homeTask, changing, label, func() (func(), error) {
		var err error
		if action == "install" {
			_, err = installOfficial(context.Background(), p, v)
		} else {
			err = linuxAction(action, p)
		}
		// Starting or stopping a service only needs a local status check.
		next := installedPath()
		s := linuxStatus(context.Background(), next, v)
		return func() {
			w.state, w.path = s, next
			if action == "launch" {
				w.homeTask.notice = "请在浏览器中登录并选择项目。"
			}
		}, err
	})
}

func (w *window) linuxView(c *ui.Context) {
	w.homeHeader(c, "刷新状态")
	s := w.state
	h := s.Linux
	if h == nil {
		return
	}
	busy, installed := w.homeTask.busy(), w.path != ""
	active := h.Active != nil && *h.Active
	canInstall := w.ready && s.ChannelAvailable && s.Available && !s.Running && (!installed || h.Active != nil && !active)
	title, detail := "尚未安装", h.Distro
	if installed {
		title, detail = "已安装 CS "+s.Installed.Version, serviceStatus(h.Active)
		if s.Installed.Version == "" {
			title = "无法识别本机版本"
		}
	} else if !s.ChannelAvailable {
		detail = "官方发布源目前只提供 Linux x64 版本。"
	}
	summary(c, title, detail, func() {
		switch {
		case !installed && canInstall:
			ui.PrimaryButton(c.Key("install"), "安装官方 CS").Disabled(busy).OnClick(func() { w.confirm = "linux-install" })
		case installed && h.Active != nil && h.SandboxIssue == "" && len(h.Missing) == 0:
			if h.Desktop {
				ui.PrimaryButton(c.Key("launch"), "打开浏览器工作区").Disabled(busy).OnClick(func() { w.doLinux("launch") })
			} else if !active {
				ui.PrimaryButton(c.Key("start"), "启动后台").Disabled(busy).OnClick(func() { w.doLinux("start") })
			}
		}
	})
	w.portableControls(c, w.path, installed && h.Desktop && h.SandboxIssue == "" && len(h.Missing) == 0)
	if installed {
		detailRow(c, "运行环境", h.Distro, func() {
			if active {
				ui.Button(c.Key("stop"), "停止 CS 后台").Disabled(busy).OnClick(func() { w.confirm = "linux-stop" })
			}
		})
		detailRow(c, "安装位置", w.path, nil)
	}
	if s.Latest != "" {
		version := s.Latest
		if s.Available && active {
			version += "，停止后台后可更新"
		}
		detailRow(c, "官方版本", version, func() {
			if installed && canInstall {
				ui.Button(c.Key("update"), "更新官方 CS").Disabled(busy).OnClick(func() { w.confirm = "linux-install" })
			}
		})
	}
	for _, issue := range []string{h.SandboxIssue, h.RuntimeError} {
		if issue != "" {
			ui.Text(c, issue).FillWidth().Selectable().Role(ui.RoleAlert)
		}
	}
	if len(h.Missing) > 0 {
		detailRow(c, "缺少依赖", strings.Join(h.Missing, "、"), func() {
			if installed && (h.ID == "ubuntu" || h.ID == "debian") {
				ui.Button(c.Key("deps"), "安装系统依赖").Disabled(busy).OnClick(func() { w.doLinux("deps") })
			}
		})
		if h.ID != "ubuntu" && h.ID != "debian" {
			ui.Text(c, "请用系统包管理器安装上述依赖，再刷新状态。").FillWidth()
		}
	}
	verb := "安装"
	if installed {
		verb = "更新"
	}
	w.ask(c, "linux-install", verb+"官方 CS "+s.Latest+"？", "将下载到当前用户目录并校验 SHA-256。安装缺少的系统依赖时会单独请求授权。", "确认"+verb, func() { w.doLinux("install") })
	w.ask(c, "linux-stop", "停止 CS 后台？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() { w.doLinux("stop") })
}
