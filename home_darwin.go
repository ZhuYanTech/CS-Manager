package main

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	localWorkspace    = "自定义模式"
	officialWorkspace = "原生模式"

	officialWorkspaceMode = 0
	localWorkspaceMode    = 1
)

func launchWorkspaceOnOpen(args []string) bool {
	return len(args) == 1 && args[0] == "launch"
}

func (w *window) launchRequested() {
	w.page = homePage
	w.openEntry(officialWorkspaceMode, false)
}

func (w *window) checkHome() { w.scanInstallations(w.path) }

func (w *window) launchMenu(item menuAction) []*mygo.MenuItem {
	if !w.state.Installed.Official {
		return nil
	}
	var items []*mygo.MenuItem
	for mode, label := range []string{officialWorkspace, localWorkspace} {
		prefix := ""
		if mode == localWorkspaceMode {
			prefix = "custom-"
		}
		items = append(items, &mygo.MenuItem{Label: label, Submenu: []*mygo.MenuItem{
			item(prefix+"launch", "启动 APP", homePage, func() { w.openEntry(mode, false) }),
			item(prefix+"web", "打开网页端", homePage, func() { w.openEntry(mode, true) }),
		}})
	}
	return items
}

// Tray and launcher must agree on which backend owns each entry.
func (w *window) openEntry(mode int, web bool) {
	if w.homeTask.busy() || w.confirm != "" {
		return
	}
	w.setMode(mode)
	if !web && w.appOpen() {
		if win := w.workspaces[localWorkspace]; mode == localWorkspaceMode && win != nil {
			if win.IsMinimized() {
				win.Restore()
			}
			win.Show()
			win.Focus()
		} else {
			w.toast = "Claude Science APP 已在运行"
		}
		return
	}
	switch {
	case mode == localWorkspaceMode:
		w.doLocalWorkspace(web)
	case web:
		w.doMacInstance("web")
	default:
		w.doMacInstance("app")
	}
}

func (w *window) refreshOnOpen() {
	w.subscription = newMacSubscription()
	w.modelKey.Mode = localmodel.Bearer
	launch := launchWorkspaceOnOpen(os.Args[1:])
	progress := &launchProgress{title: "正在检测环境", icon: packageIcon, total: 2, detail: "检测安装状态"}
	w.progressJob(reading, progress, func(report launchReport) (func(), error) {
		ctx := context.Background()
		prefs := loadWorkspacePrefs()
		workspace, workspaceErr := inspectWorkspace(ctx, prefs)
		preferred := ""
		var extra []string
		if prefs.Source != "" {
			extra = append(extra, prefs.Source)
		}
		if workspace.Running && !launch {
			preferred = prefs.Source
		}
		report(2, "检查本机版本和运行状态")
		scan, err := scanMac(ctx, preferred, extra)
		return func() {
			w.extraApps = extra
			w.draft, w.saved, w.workspace = prefs, prefs, workspace
			if workspace.Running && !launch {
				w.workspaceMode = localWorkspaceMode
			}
			w.applyScan(scan)
			w.applyPreferred()
			w.refreshSubscription(true)
			w.checkLatestOnOpen()
			if launch && err == nil && !w.appOpen() && w.buildBlock() == "" {
				w.doMacInstance("app")
			} else {
				w.probeLauncher()
			}
		}, cmp.Or(err, workspaceErr)
	})
}

func (w *window) doMacInstance(action string) {
	if w.homeTask.busy() || action == "app" && w.appOpen() {
		return
	}
	if action != "stop" && w.buildBlock() != "" {
		w.homeTask.notice = w.buildBlock()
		return
	}
	p, id, builds := w.path, w.state.Installed, slices.Clone(w.builds)
	w.generation++
	work := func(report launchReport) (func(), error) {
		ctx := context.Background()
		list, err := macProcessList()
		if err != nil || otherActiveBuild(builds, p, list) != "" {
			return nil, errors.New("请确认其他版本已退出，再启动所选版本")
		}
		if actual, e := identifyApp(p); e != nil || actual != id || !id.Official {
			return nil, errors.New("所选应用发生变化，请重新检测版本")
		}
		switch action {
		case "app":
			report(2, "等待桌面应用启动")
			err = launchMacDesktop(ctx, p)
		case "web":
			report(2, "连接本机服务")
			err = openOfficialWeb(ctx, p, func() { report(3, "打开系统默认浏览器") })
		case "stop":
			if _, desktop := processesAt(p, list); desktop {
				return nil, errors.New("请先退出正在运行的 APP")
			}
			cli, e := bundledCLI(p)
			if e != nil {
				return nil, e
			}
			err = controlInstance(ctx, cli, "stop")
		}
		// The launch already confirmed the process or listener. Publish that
		// result right away, then reconcile any external changes asynchronously.
		return func() {
			if err == nil {
				if action == "app" {
					w.state.DesktopRunning = true
				} else {
					running := action == "web"
					w.state.LocalRunning = &running
				}
				w.state.Running = w.state.DesktopRunning || w.backendRunning()
			}
			w.probeLauncher()
		}, err
	}
	if action == "stop" {
		w.job(&w.homeTask, changing, "正在停止本地实例…", func() (func(), error) { return work(nil) })
		return
	}
	steps := 2
	if action == "web" {
		steps = 3
	}
	w.launchJob(action == "web", steps, "验证官方应用签名", work)
}

//go:embed resources/icon.png
var managerIconPNG []byte

var managerIcon, _ = ui.DecodeBitmap(managerIconPNG)

func (w *window) platformView(c *ui.Context) {
	if w.page != homePage && w.page != "" {
		w.sidebarView(c)
		w.confirmAction(c)
		return
	}
	w.home(c)
}

type launchSpacing struct {
	inset, section, pad, gap, bar float32
}

func spacing(c *ui.Context) launchSpacing {
	_, height := c.Size()
	switch {
	case height < 490:
		return launchSpacing{16, 9, 10, 6, 10}
	case height < 540:
		return launchSpacing{20, 12, 12, 8, 12}
	default:
		return launchSpacing{24, 18, 17, 13, 15}
	}
}

func launchPaper(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#252B33").Alpha(.94)
	}
	return ui.Hex("#FFFFFF").Alpha(.88)
}

func launchGroup(c *ui.Context) ui.Element {
	return ui.Column(c).FillWidth().Radius(12).Background(launchPaper(c)).
		Border(1, c.Theme().Border.Alpha(0.82)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.035))
}

func (w *window) confirmAction(c *ui.Context) {
	var title, detail, label string
	var action func()
	switch w.confirm {
	case "stop-local":
		title, detail, label = "停止本地实例？", "停止本地实例会中断正在运行的任务，网页端也会断开连接。", "确认停止"
		action = func() { w.doMacInstance("stop") }
	case "stop-workspace":
		title, detail, label = "停止后台？", "仅空闲后台可以停止；有任务运行时会拒绝操作。停止成功后 APP 和网页端都会断开，已保存的项目和对话会保留。", "确认停止"
		action = w.stopLocalWorkspace
	case "install":
		title, detail, label = "更新 Claude Science？", "将备份当前应用并安装官方 "+w.state.Latest+"。", "确认更新"

		action = func() { w.changeMacInstall("install") }
	case "restore":
		title, detail, label = "恢复上次安装？", "将恢复应用备份，用户数据库保留当前版本。", "确认恢复"
		action = func() { w.changeMacInstall("restore") }
	default:
		return
	}
	w.ask(c, w.confirm, title, detail, label, action)
}

func (w *window) home(c *ui.Context) {
	sp := spacing(c)
	switch w.page {
	case versionsPage:
		heading(c, versionsPage)
		w.versionPanel(c, sp)
		w.homeTask.feedback(c)
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, "Science 已迁至 Claude 桌面端。").Grow(1).TextColor(c.Theme().TextMuted)
			ui.Button(c.Key("open-claude"), "打开 Claude").Disabled(w.homeTask.busy()).OnClick(w.openClaudeDesktop)
		})
		return
	case localPage:
		heading(c, localPage)
		w.localConnectionFields(c, sp)
		w.homeTask.feedback(c)
		ui.Text(c, "本机服务使用 Anthropic Messages。其他协议请在「模型配置」中选择。").FillWidth().LineHeight(1.45).TextColor(c.Theme().TextMuted)
		return
	}
	custom := w.workspaceMode == localWorkspaceMode
	accent := ui.Hex("#4C539A")
	if custom {
		accent = ui.Hex("#176959")
	}
	if c.Theme().Dark {
		accent = ui.Hex("#BAC0FC")
		if custom {
			accent = ui.Hex("#8BD9B9")
		}
	}
	c.SetTheme(c.Theme().WithAccent(accent))
	ui.Column(c).Fill().AlignItems(ui.Center).Children(func() {
		launcherBackdrop(c, custom)
		w.launchToolbar(c, sp)
		ui.Spacer(c)
		ui.Column(c.Key("launcher")).FillWidth().MaxWidth(640).Padding(0, sp.inset).Gap(13).AlignItems(ui.Center).Children(func() {
			ui.Image(c, managerIcon).Size(84, 84)
			ui.Text(c, "Claude Science").FontSize(30).FontWeight(700).Role(ui.RoleHeading)
			w.launchStatus(c)
			if w.launch != nil {
				ui.Column(c.Key("launch-progress")).FillWidth().Padding(16, 24).Gap(9).Children(func() { w.launch.view(c) })
				return
			}
			if w.ready && w.state.DetectedPath == "" {
				ui.PrimaryButton(c.Key("install"), "一键安装").Padding(10, 28).Disabled(w.homeTask.busy()).OnClick(func() { w.changeMacInstall("install") })
				w.homeTask.feedback(c)
				return
			}
			if !w.ready {
				w.homeTask.feedback(c)
				return
			}
			if custom {
				w.modelSummary(c)
			}
			w.launchFooter(c, sp, custom)
		})
		ui.Spacer(c)
		ui.Box(c).Height(44)
	})
	w.confirmAction(c)
}

var settingsIcon = lineIcon(`<circle cx="12" cy="12" r="3.2"/><path d="M9.5 4.2 10 2h4l.5 2.2 2.1 1.2 2.2-.6 2 3.4-1.6 1.7v4.2l1.6 1.7-2 3.4-2.2-.6-2.1 1.2L14 22h-4l-.5-2.2-2.1-1.2-2.2.6-2-3.4 1.6-1.7V9.9L3.2 8.2l2-3.4 2.2.6Z"/>`)

func (w *window) launchToolbar(c *ui.Context, sp launchSpacing) {
	ui.Row(c).FillWidth().Padding(sp.bar, sp.inset).Children(func() {
		ui.Box(c).Width(36)
		ui.Spacer(c)
		w.modeSelector(c)
		ui.Spacer(c)
		ui.Button(c.Key("settings"), "").Label("设置").Tooltip("设置").Padding(0).Justify(ui.Center).AlignItems(ui.Center).Size(36, 36).Radius(10).Background(launchPaper(c)).Children(func() {
			ui.Icon(c, settingsIcon).Size(20, 20)
		}).OnClick(func() { w.page = modelsPage })
	})
}

func (w *window) modelSummary(c *ui.Context) {
	if w.workspace.Running && w.saved.Model != "" {
		ui.Text(c, "当前模型 · "+w.saved.Model).SingleLine().MaxWidth(480).Tooltip(w.saved.Model)
		return
	}
	if p := w.activeChoice; p.Model != "" {
		connectionStatus(c, w.checkLatency(p), p.Protocol+" · "+p.title())
	} else if w.draft.Model != "" {
		connectionStatus(c, w.catalogElapsed, w.draft.Model)
	}
}

func (w *window) launchFooter(c *ui.Context, sp launchSpacing, custom bool) {
	blocked := w.launchBlock()
	ui.Row(c).Gap(10).Padding(sp.gap, 0).Children(func() {
		if w.backendRunning() && (custom || !w.appOpen()) {
			w.stopButton(c, custom)
		}
		if custom && w.workspace.Unknown {
			iconButton(c.Key("workspace-refresh"), "刷新状态", reloadIcon, false).Height(35).Disabled(w.homeTask.busy()).OnClick(w.refreshLocalWorkspace)
		}
		w.launchButton(c, false, blocked != "")
		w.launchButton(c, true, blocked != "" && !(custom && w.canVisitWorkspace()))
	})
	detail := blocked
	if custom && detail == "" {
		detail = "使用原有项目和历史记录"
	}
	if detail != "" || w.homeTask.notice != "" {
		ui.Row(c).Gap(8).Children(func() { w.launchMessage(c, detail) })
	}
}

var launcherPanelMotion = ui.ElementTransition{
	Colors: true, Duration: 160 * time.Millisecond, ExitDuration: 90 * time.Millisecond,
	Enter: &ui.Motion{Y: 3}, Exit: &ui.Motion{Y: -2},
}

var launcherStatusMotion = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: .6}}
var launcherMessageMotion = ui.ContentTransition{Animation: &ui.Animation{Duration: 140 * time.Millisecond}}

func (w *window) launchBlock() string {
	if block := w.buildBlock(); block != "" {
		return block
	}
	if w.workspaceMode == localWorkspaceMode {
		return w.customLaunchBlock()
	}
	return ""
}

func (w *window) launchStatus(c *ui.Context) {
	t := c.Theme()
	status, color := "已安装", t.TextMuted
	switch {
	case !w.ready:
		status = "检测中"
	case w.state.DetectedPath == "":
		status = "未安装"
	case !w.state.Installed.Official:
		status, color = "待验证", t.Warning
	case w.workspaceMode == localWorkspaceMode && w.workspace.Unknown:
		status, color = "状态未知", t.Warning
	case w.appOpen():
		status, color = "运行中", t.Success
	case w.backendRunning():
		status, color = "后台运行中", t.Success
	case w.workspaceMode == officialWorkspaceMode && w.otherRunning != "":
		status, color = "其他版本运行中", t.Warning
	}
	ui.Row(c).Gap(7).Children(func() {
		ui.Text(c.Key(status), status).Role(ui.RoleStatus).TextColor(color).Transition(launcherStatusMotion)
		if v := w.state.Installed.Version; v != "" {
			ui.Text(c, "·  "+v).TextColor(t.TextMuted)
		}
	})
}

func (w *window) launchMessage(c *ui.Context, detail string) {
	t := c.Theme()
	color := t.TextMuted
	if w.homeTask.notice != "" {
		detail = w.homeTask.notice
		color = t.Text
		if w.homeTask.failed {
			color = t.Danger.Mix(t.Text, .2)
		}
	}
	if w.homeTask.busy() {
		ui.Spinner(c).Size(14, 14).Shrink(0)
	}
	ui.Text(c.Key("launcher-message"), detail).Role(ui.RoleStatus).TextColor(color).MinWidth(0).MaxLines(2).
		Tooltip(detail).ContentTransition(launcherMessageMotion)
}

func (w *window) versionPanel(c *ui.Context, sp launchSpacing) {
	t, s := c.Theme(), w.state

	installed := s.Installed.Version != ""
	missing := w.ready && s.DetectedPath == ""
	info := "正在检测本机应用…"
	if installed {
		info = s.DetectedPath
		if s.Installed.Official {
			info = "官方签名   ·   " + info
		} else {
			info = "本地签名   ·   " + info
		}
	} else if missing {
		info = "安装官方版本后，可从这里启动 APP 或网页端"
	} else if w.ready {
		info = "无法验证当前应用，请选择其他安装"
	}
	details := info
	badge, color := "", t.TextMuted
	ahead := false
	if installed && s.Latest != "" {
		order, err := compareVersions(s.Installed.Version, s.Latest)
		ahead = err == nil && order > 0
	}
	switch {
	case w.feedPending:
		badge = "正在检查更新…"
	case w.feedErr != nil:
		badge = "最新版本待确认"
		details = w.feedErr.Error()
		var requestErr *url.Error
		switch {
		case errors.Is(w.feedErr, context.DeadlineExceeded):
			info = "连接官方更新源超时。点「检查版本」重试。"
		case errors.As(w.feedErr, &requestErr):
			info = "无法连接官方更新源。请检查网络后点「检查版本」重试。"
		default:
			info = w.feedErr.Error() + "。点「检查版本」重试。"
		}
	case w.feedArchived:
		badge = "本地归档 " + s.Latest
		if missing {
			info = "官方更新源暂不可用，将从本地归档安装。"
		}
	case s.Available && installed && s.Latest != "":
		badge, color = "新版 "+s.Latest, t.Accent
		if s.Running {
			badge = "退出后可更新"
		}
		if !s.Installed.Official {
			badge = "需官方版本"
		}
	case ahead:
		badge, color = "本机版本较新", t.Accent
	case s.Latest != "" && installed:
		badge, color = "已是最新", t.Success
	case missing && s.Latest != "":
		badge = "最新版 " + s.Latest
	}
	launchGroup(c).Padding(sp.pad, 18).Gap(sp.gap).Children(func() {
		ui.Row(c).FillWidth().Gap(7).Children(func() {
			ui.Icon(c, packageIcon).FontSize(t.Rem(1.4)).TextColor(t.Accent)
			ui.Text(c, "本机版本").FontWeight(600).FontSize(t.Rem(1.1)).SingleLine().Shrink(0)
			if installed {
				if i := w.selectedBuild(); i >= 0 && len(w.builds) > 1 {
					labels := w.buildLabels()
					label := labels[i]
					if ui.Select(c.Key("version-select"), &label, labels).Label("选择启动版本").Width(115).MinWidth(0).Tooltip(s.DetectedPath).Disabled(w.homeTask.busy()).Changed() {
						if idx := slices.Index(labels, label); idx >= 0 {
							w.scanInstallations(w.builds[idx].path)
						}
					}
				} else {
					ui.Text(c, s.Installed.Version).FontWeight(650).Tooltip(s.DetectedPath)
				}
			} else if missing {
				ui.Text(c, "未安装").TextColor(t.TextMuted).SingleLine().Shrink(0)
			}
			if badge != "" {
				ui.Text(c, badge).TextColor(color).MinWidth(0).SingleLine().FontSize(t.Rem(.94)).Tooltip(badge)
			}
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			iconButton(c.Key("check"), "检查版本", reloadIcon, false).Disabled(w.homeTask.busy()).OnClick(func() { w.scanInstallations(w.path) })
			ui.Button(c.Key("workspace-source"), "选择应用…").Disabled(w.homeTask.busy()).OnClick(w.pickOfficialApp)
			if missing || installed && s.Available {
				label := "升级安装"
				if missing || !s.Installed.Official {
					label = "安装官方版"
				}
				ui.PrimaryButton(c.Key("install"), label).Disabled(w.homeTask.busy() || s.Running).OnClick(func() {
					if missing {
						w.changeMacInstall("install")
					} else {
						w.confirm = "install"
					}
				})
			}
		})

		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, info).Grow(1).MinWidth(0).SingleLine().TruncateMiddle().TextColor(t.TextMuted).Tooltip(details)
			if installed {
				w.restoreButton(c)
			}
		})
	})
}
func (w *window) restoreButton(c *ui.Context) {
	if w.state.backupVersion != "" && !w.state.Running {
		ui.Button(c.Key("restore"), "恢复上次安装").Tooltip("恢复到 " + w.state.backupVersion).Disabled(w.homeTask.busy()).OnClick(func() { w.confirm = "restore" })
	}
}

func (w *window) stopButton(c *ui.Context, custom bool) {
	label, confirm, tooltip := "停止本地实例", "stop-local", "停止会中断正在运行的任务"
	if custom {
		label, confirm, tooltip = "停止后台", "stop-workspace", "仅可停止空闲后台；成功后会断开 APP 和网页端"
	}
	btn := footerButton(c.Key(confirm), label, stopIcon, false).Disabled(w.homeTask.busy())
	t := c.Theme()
	background := t.Danger
	if !btn.IsDisabled() {
		switch {
		case btn.Pressed():
			background = t.Danger.Mix(t.Background, .22)
		case btn.Hovered():
			background = t.Danger.Mix(t.Background, .10)
		}
	}
	btn.Background(background).BorderColor(background).TextColor(ui.Hex("#FFFFFF")).
		Tooltip(tooltip).OnClick(func() { w.confirm = confirm })
}

func (w *window) launchButton(c *ui.Context, web, blocked bool) {
	label, icon, key, active := "启动 APP", playIcon, "workspace-window", w.appOpen()
	if web {
		label, icon, key, active = "启动网页端", browserIcon, "workspace-browser", false
		if w.backendRunning() || w.appOpen() {
			label = "打开网页端"
		}
	} else if active {
		label, icon = "APP 运行中", checkIcon
	}
	// The custom window belongs to Manager and can be brought forward directly.
	resume := active && w.workspaceMode == localWorkspaceMode
	if resume {
		label, icon = "返回 APP", desktopIcon
	}
	btn := footerButton(c.Key(key), label, icon, !web && (!active || resume)).
		Disabled(w.homeTask.busy() || !resume && (active || blocked))
	switch {
	case active && !resume:
		btn.DimDisabled(false).TextColor(c.Theme().Success).Background(c.Theme().Success.Alpha(.13)).
			Tooltip("退出 APP 后可停止本地实例")
	case resume:
		btn.Tooltip("返回自定义模式窗口")
	case web && w.workspaceMode == localWorkspaceMode && w.canVisitWorkspace():
		btn.Tooltip("在浏览器中打开运行中的服务")
	case web:
		btn.Tooltip("使用系统默认浏览器打开 Claude Science")
	}
	btn.OnClick(func() { w.openEntry(w.workspaceMode, web) })
}
