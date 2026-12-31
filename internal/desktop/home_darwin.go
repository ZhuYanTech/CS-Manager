package desktop

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
	if !w.state.Ready() {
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
	if w.state.Installed.Version != science.Version {
		w.homeTask.notice = "请先安装 Claude Science " + science.Version
		return
	}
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
		prefs := macworkspace.LoadPrefs()
		workspace, workspaceErr := macworkspace.Inspect(ctx, prefs)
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
			if scan.path == "" {
				w.ready = false
				return
			}
			w.applyScan(scan)
			w.applyPreferred()
			w.refreshSubscription(true)
			w.checkLatestOnOpen()
			w.onModeSelected()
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
		list, err := science.MacProcessList()
		if err != nil || otherActiveBuild(builds, p, list) != "" {
			return nil, errors.New("请确认其他版本已退出，再启动所选版本")
		}
		if actual, e := science.IdentifyApp(p); e != nil || actual != id || !id.Official {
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
			if _, desktop := science.ProcessesAt(p, list); desktop {
				return nil, errors.New("请先退出正在运行的 APP")
			}
			cli, e := science.BundledCLI(p)
			if e != nil {
				return nil, e
			}
			err = science.ControlInstance(ctx, cli, "stop")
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
	default:
		return
	}
	w.ask(c, w.confirm, title, detail, label, action)
}

func (w *window) modelSummary(c *ui.Context) {
	if w.workspace.Running && w.saved.Model != "" {
		ui.Text(c, "当前模型 · "+w.saved.Model).SingleLine().MaxWidth(480).Tooltip(w.saved.Model)
		return
	}
	w.modelPickerView(c)
}

func (w *window) onModeSelected() {
	if w.workspaceMode == localWorkspaceMode && !w.workspace.Running && w.state.Installed.Version == science.Version {
		w.checkModelOptions()
	} else {
		w.cancelModelCheck()
	}
}

func (w *window) home(c *ui.Context) {
	custom := w.workspaceMode == localWorkspaceMode
	w.launchFrame(c, func(sp launchSpacing) {
		if w.launch != nil {
			ui.Column(c.Key("launch-progress")).FillWidth().Padding(16, 18).Gap(9).Children(func() { w.launch.view(c) })
			return
		}
		if w.installView(c) {
			return
		}
		w.launchStatus(c)
		if custom {
			w.modelSummary(c)
		}
		w.launchActions(c, sp, custom)
	})
	w.confirmAction(c)
}

func (w *window) launchActions(c *ui.Context, sp launchSpacing, custom bool) {
	blocked := w.launchBlock()
	missing := custom && !w.workspace.Running && !w.modelReady()
	stop := w.backendRunning() && (custom || !w.appOpen())
	refresh := custom && w.workspace.Unknown
	row := ui.Row(c).Gap(12).Padding(sp.gap+4, 0)
	// Never fly a launch button across the stop or refresh target.
	if !stop && !refresh {
		row.Transition(sharedPart("launch-actions"))
	}
	row.Children(func() {
		if stop {
			w.stopButton(c, custom)
		}
		if refresh {
			footerButton(c.Key("workspace-refresh"), "刷新状态", reloadIcon, false).Disabled(w.homeTask.busy()).OnClick(w.refreshLocalWorkspace)
		}
		w.launchButton(c, false, missing || blocked != "")
		w.launchButton(c, true, missing || blocked != "" && !(custom && w.canVisitWorkspace()))
	})
}

func (w *window) modeHint(c *ui.Context) {
	if w.launch != nil {
		return
	}
	detail := w.launchBlock()
	if w.workspaceMode == localWorkspaceMode {
		switch {
		case !w.workspace.Running && !w.workspace.Unknown && !w.modelReady():
			detail = "在设置中添加模型，或检查现有连接"
			if w.checkingModels() {
				detail = "仅读取模型目录，不发送对话"
			}
		case detail == "":
			detail = "使用原有项目和历史记录"
		}
	} else if detail == "" {
		detail = "Claude Science " + science.Version + " 是最后一个独立版本"
	}
	w.launchMessage(c, detail)
}

var launcherPanelMotion = ui.ElementTransition{
	Colors: true, Duration: 160 * time.Millisecond, ExitDuration: 90 * time.Millisecond,
	Enter: &ui.Motion{Y: 3}, Exit: &ui.Motion{Y: -2},
}

var launcherStatusMotion = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: .6}}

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
	ui.Row(c).Gap(6).Transition(sharedPart("status")).Children(func() {
		if status == "已安装" || status == "运行中" || status == "后台运行中" {
			ui.Icon(c, launchReadyIcon).Size(15, 15).TextColor(t.Success)
		}
		ui.Text(c.Key(status), status).Role(ui.RoleStatus).TextColor(color).Transition(launcherStatusMotion)
		if v := w.state.Installed.Version; v != "" {
			ui.Text(c, "·  "+v).TextColor(t.TextMuted)
		}
	})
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
	label, icon, key, active := "启动 APP", desktopIcon, "workspace-window", w.appOpen()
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
	btn := footerButton(c.Key(key), label, icon, !active || resume).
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

func (w *window) installExtras(c *ui.Context) {
	if w.state.Running && !w.state.DesktopRunning && w.backendRunning() {
		w.stopButton(c, false)
	}
}
func scanAfterInstall(target string) (func(*window), error) {
	scan, err := scanMac(context.Background(), target, []string{target})
	if err != nil {
		return nil, err
	}
	return func(w *window) { w.applyScan(scan); w.checkLatestOnOpen(); w.probeLauncher() }, nil
}
