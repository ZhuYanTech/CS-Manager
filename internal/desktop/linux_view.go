package desktop

import (
	"context"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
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
			_, err = science.InstallOfficial(context.Background(), p, v)
		} else {
			err = science.LinuxAction(action, p)
		}
		// Starting or stopping a service only needs a local status check.
		next := science.InstalledPath()
		s := science.LinuxStatus(context.Background(), next, v)
		return func() {
			w.state, w.path = s, next
			if action == "launch" {
				w.homeTask.notice = "请在浏览器中登录并选择项目。"
			}
		}, err
	})
}

func (w *window) linuxView(c *ui.Context) {
	s := w.state
	h := s.Linux
	if h == nil {
		return
	}
	busy, installed := w.homeTask.busy(), w.path != ""
	active := h.Active != nil && *h.Active
	canInstall := w.ready && s.ChannelAvailable && s.Available && !s.Running && (!installed || h.Active != nil && !active)
	title, detail := "尚未安装", ""
	if installed {
		title, detail = "已安装 CS "+s.Installed.Version, serviceStatus(h.Active)
		if s.Installed.Version == "" {
			title = "无法识别本机版本"
		}
	} else if !s.ChannelAvailable {
		detail = "官方发布源目前只提供 Linux x64 版本。"
	}
	if h.Distro != "" {
		ui.Row(c).Gap(8).MaxWidth(510).Children(func() {
			ui.Icon(c, desktopIcon).Size(16, 16).TextColor(c.Theme().Accent)
			ui.Text(c, h.Distro).SingleLine().MinWidth(0).Selectable().Tooltip(h.Distro).TextColor(c.Theme().TextMuted)
		})
	}
	runtimeStatus(c, title, detail)
	canInstallDeps := h.ID == "ubuntu" || h.ID == "debian"
	if len(h.Missing) > 0 || h.SandboxIssue != "" || h.RuntimeError != "" {
		// Limit how much space diagnostics can take away from the actions.
		ui.Column(c).FillWidth().MaxWidth(530).Gap(3).Children(func() {
			if len(h.Missing) > 0 {
				note := "缺少依赖  " + strings.Join(h.Missing, "、")
				if !canInstallDeps {
					note += "。请用系统包管理器安装后刷新。"
				}
				ui.Text(c, note).FillWidth().SingleLine().Tooltip(note).Selectable().TextColor(c.Theme().Warning)
			}
			lines := 2
			if _, height := c.Size(); height < 460 && h.SandboxIssue != "" && h.RuntimeError != "" {
				lines = 1
			}
			for _, issue := range []string{h.SandboxIssue, h.RuntimeError} {
				if issue != "" {
					ui.Text(c, issue).FillWidth().FontSize(13).MaxLines(lines).Tooltip(issue).Selectable().Role(ui.RoleAlert)
				}
			}
		})
	}
	ui.Row(c).Gap(10).Children(func() {
		switch {
		case !installed && canInstall:
			footerButton(c.Key("install"), "安装官方 CS", packageIcon, true).Disabled(busy).OnClick(func() { w.confirm = "linux-install" })
		case installed && len(h.Missing) != 0 && canInstallDeps:
			footerButton(c.Key("deps"), "安装系统依赖", packageIcon, true).Disabled(busy).OnClick(func() { w.doLinux("deps") })
		case installed && s.Installed.Version == science.Version && h.Active != nil && h.SandboxIssue == "" && len(h.Missing) == 0:
			if h.Desktop {
				webLaunchButton(c, active, busy).OnClick(func() { w.doLinux("launch") })
			} else if !active {
				footerButton(c.Key("start"), "启动后台", serviceIcon, true).Disabled(busy).OnClick(func() { w.doLinux("start") })
			}
		}
		if installed && active {
			footerButton(c.Key("stop"), "停止 CS 后台", stopIcon, false).Disabled(busy).OnClick(func() { w.confirm = "linux-stop" })
		}
		footerButton(c.Key("check"), "刷新状态", reloadIcon, false).Disabled(busy).OnClick(w.refresh)
	})
	verb := "安装"
	if installed {
		verb = "更新"
	}
	w.ask(c, "linux-install", verb+"官方 CS "+s.Latest+"？", "将下载到当前用户目录并校验 SHA-256。安装缺少的系统依赖时会单独请求授权。", "确认"+verb, func() { w.doLinux("install") })
	w.ask(c, "linux-stop", "停止 CS 后台？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() { w.doLinux("stop") })
}
