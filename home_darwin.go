package main

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	localWorkspace    = "自定义模型"
	officialWorkspace = "原版模式"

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
	w.modelKey.Mode = localmodel.Bearer
	launch := launchWorkspaceOnOpen(os.Args[1:])
	progress := &launchProgress{title: "正在检测环境", icon: packageIcon, total: 2, detail: "读取工作区状态"}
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
	if w.page == modelsPage || w.page == aboutPage {
		w.sidebarView(c)
		return
	}
	w.home(c)
}

type launchSpacing struct {
	inset, section, pad, gap, icon, bar float32
}

func spacing(c *ui.Context) launchSpacing {
	_, height := c.Size()
	switch {
	case height < 490:
		return launchSpacing{16, 9, 10, 6, 46, 10}
	case height < 540:
		return launchSpacing{20, 12, 12, 8, 50, 12}
	default:
		return launchSpacing{24, 18, 17, 13, 56, 15}
	}
}

func launchPaper(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#2A2D32")
	}
	return ui.Hex("#FFFFFF")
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
		title, detail, label = "停止本地实例？", "请先保存正在进行的工作。", "确认停止"
		action = func() { w.doMacInstance("stop") }
	case "stop-workspace":
		title, detail, label = "停止后台？", "已保存的项目和对话可以再次打开。", "确认停止"
		action = w.stopLocalWorkspace
	case "install":
		title, detail, label = "更新 Claude Science？", "将备份当前应用并安装官方 "+w.state.Latest+"。", "确认更新"
		if w.state.Installed == pinnedSource() && w.state.Latest != pinnedVersion {
			detail += " 自定义模型仍需 " + pinnedVersion + "，请保留该版本。"
		}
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
	custom := w.workspaceMode == localWorkspaceMode
	var blocked string
	if !custom {
		if _, h := c.Size(); h >= 530 {
			sp.section, sp.pad, sp.gap = 24, 22, 17
		} else if h >= 440 {
			sp.section, sp.pad, sp.gap = 15, 15, 11
		}
	}
	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c.Key("launcher")).FillWidth().Grow(1).AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(940).Padding(sp.section, sp.inset).Gap(sp.section).Children(func() {
				w.launchHeader(c, sp)
				w.versionPanel(c, sp)
				if custom {
					w.localConnectionFields(c, sp)
				}
				// Resolve a single state for both actions after processing input.
				blocked = w.launchBlock()
				if !custom {
					w.openingPanel(c, sp, blocked != "")
				}
				w.managerRow(c)
			})
		})
		ui.Divider(c)
		ui.Row(c).FillWidth().Shrink(0).Background(launchPaper(c)).Justify(ui.Center).Children(func() {
			if w.launch != nil {
				ui.Column(c.Key("launch-progress")).FillWidth().MaxWidth(940).Padding(sp.bar, sp.inset).Gap(9).Children(func() {
					w.launch.view(c)
				})
				return
			}
			ui.Row(c).FillWidth().MaxWidth(940).Padding(sp.bar, sp.inset).Gap(10).Children(func() {
				detail := blocked
				if detail == "" {
					switch {
					case w.appOpen():
						detail = "APP 运行中，可同时打开网页端"
					case w.backendRunning():
						detail = "后台运行中，可随时打开网页端"
					default:
						detail = "APP 和网页端可同时使用"
					}
				}
				w.launchMessage(c, detail)
				if w.backendRunning() {
					if custom {
						ui.Button(c, "停止后台").Disabled(w.homeTask.busy()).OnClick(func() { w.confirm = "stop-workspace" })
					} else if !w.appOpen() {
						ui.Button(c, "停止本地实例").Disabled(w.homeTask.busy()).OnClick(func() { w.confirm = "stop-local" })
					}
				}
				if custom {
					if w.workspace.Unknown {
						ui.Button(c, "刷新状态").Disabled(w.homeTask.busy()).OnClick(w.refreshLocalWorkspace)
					}
					w.launchButton(c, false, blocked != "")
					w.launchButton(c, true, blocked != "" && !w.canVisitWorkspace())
				}
			})
		})
	})
	w.confirmAction(c)
}

func (w *window) launchBlock() string {
	if block := w.buildBlock(); block != "" {
		return block
	}
	if w.workspaceMode == localWorkspaceMode {
		return w.customLaunchBlock()
	}
	return ""
}

func (w *window) launchHeader(c *ui.Context, sp launchSpacing) {
	t := c.Theme()
	hint := "使用 Claude 账号与官方模型"
	status, color := "未启动", t.TextMuted
	switch {
	case w.launch != nil && w.ready && !w.backendRunning() && !w.appOpen():
		status, color = "启动中", t.Accent
	case w.appOpen():
		status, color = "运行中", t.Success
	case w.backendRunning():
		status, color = "后台运行中", t.Success
	case !w.ready:
		status = "检测中"
	case w.state.DetectedPath == "":
		status = "未安装"
	case !w.state.Installed.Official:
		status, color = "待验证", t.Warning
	case w.workspaceMode == localWorkspaceMode && w.workspace.Unknown:
		status, color = "状态未知", t.Warning
	case w.workspaceMode == officialWorkspaceMode && w.otherRunning != "":
		status, color = "其他版本运行中", t.Warning
	}
	if w.workspaceMode == localWorkspaceMode {
		hint = "使用自定义模型服务"
	}
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		ui.Image(c, managerIcon).Size(sp.icon, sp.icon).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).Gap(10).Children(func() {
				ui.Text(c, "Claude Science").FontSize(t.Rem(1.58)).FontWeight(650).Role(ui.RoleHeading)
				ui.Row(c).Gap(6).Padding(4, 10).Radius(16).Background(color.Alpha(.13)).Children(func() {
					ui.Row(c).Size(8, 8).Radius(4).Background(color)
					ui.Text(c, status).Role(ui.RoleStatus).FontWeight(650).TextColor(color).SingleLine()
				})
			})
			ui.Text(c, hint).TextColor(t.TextMuted)
		})
		ui.Text(c, "启动模式").TextColor(t.TextMuted)
		w.modeSelector(c)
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
	ui.Text(c, detail).Role(ui.RoleStatus).TextColor(color).Grow(1).MinWidth(0).MaxLines(2).Tooltip(detail)
}

func (w *window) versionPanel(c *ui.Context, sp launchSpacing) {
	t, s := c.Theme(), w.state
	compact := w.workspaceMode == localWorkspaceMode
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
	badge, color := "", t.TextMuted
	switch {
	case w.feedPending:
		badge = "正在检查更新…"
	case w.feedFailed:
		badge = "更新检查失败"
	case s.Available && installed && s.Latest != "":
		badge, color = "有新版本 "+s.Latest, t.Accent
		if s.Running {
			badge = "退出后可更新"
		}
		if !s.Installed.Official {
			badge = "需官方版本"
		}
	case s.Latest != "" && installed:
		badge, color = "已是最新", t.Success
	case missing && s.Latest != "":
		badge = "最新版 " + s.Latest
	}
	launchGroup(c).Padding(sp.pad, 18).Gap(sp.gap).Children(func() {
		ui.Row(c).FillWidth().Gap(9).Children(func() {
			ui.Icon(c, packageIcon).FontSize(t.Rem(1.4)).TextColor(t.Accent)
			ui.Text(c, "本机版本").FontWeight(600).FontSize(t.Rem(1.1))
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
				ui.Text(c, "未安装").TextColor(t.TextMuted)
			}
			if badge != "" {
				ui.Text(c, badge).TextColor(color).MinWidth(0).SingleLine().FontSize(t.Rem(.94)).Tooltip(badge)
			}
			ui.Spacer(c)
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
		if !compact || missing {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				ui.Text(c, info).Grow(1).MinWidth(0).SingleLine().TruncateMiddle().TextColor(t.TextMuted).Tooltip(info)
				if installed {
					w.restoreButton(c)
				}
			})
		}
	})
}
func (w *window) restoreButton(c *ui.Context) {
	if w.state.backupVersion != "" && !w.state.Running {
		ui.Button(c.Key("restore"), "恢复上次安装").Tooltip("恢复到 " + w.state.backupVersion).Disabled(w.homeTask.busy()).OnClick(func() { w.confirm = "restore" })
	}
}
func (w *window) managerRow(c *ui.Context) {
	t := c.Theme()
	label := strings.TrimSpace(buildVersion)
	if w.npmLatest != "" {
		label += " · 最新 " + w.npmLatest
	}
	ui.Row(c).FillWidth().Padding(0, 4).Gap(9).Children(func() {
		ui.Icon(c, settingsIcon).FontSize(t.Rem(1.3)).TextColor(t.TextMuted)
		ui.Text(c, "CS Manager").FontWeight(600)
		ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().TextColor(t.TextMuted).Tooltip(label)
		if w.workspaceMode == localWorkspaceMode {
			if w.state.Installed.Version != "" {
				w.restoreButton(c)
			}
		}
		ui.Button(c, modelsPage).OnClick(func() { w.page = modelsPage })
		if w.npmAvailable {
			ui.Button(c, "查看更新").OnClick(func() { w.page = aboutPage })
		} else {
			ui.Button(c, "检查管理器更新").Disabled(w.managerTask.busy()).OnClick(func() {
				w.page = aboutPage
				w.checkManager()
			})
		}
	})
}
func (w *window) openingPanel(c *ui.Context, sp launchSpacing, blocked bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(sp.section).Children(func() {
		for _, web := range []bool{false, true} {
			title, description, icon, active := "桌面 APP", "使用所选版本的原生应用", desktopIcon, w.appOpen()
			if web {
				title, description, icon, active = "网页端", "在系统默认浏览器中打开工作区", browserIcon, false
			}
			card := launchGroup(c).Grow(1).MinWidth(0).Padding(sp.pad+2, 18).Gap(sp.gap + 3)
			if active {
				card.Border(1, t.Success.Alpha(.65)).Background(t.Success.Alpha(.07))
			}
			card.Children(func() {
				ui.Row(c).Gap(8).FillWidth().Children(func() {
					ui.Icon(c, icon).FontSize(t.Rem(1.6)).TextColor(t.Accent)
					ui.Text(c, title).FontSize(t.Rem(1.16)).FontWeight(650)
				})
				ui.Text(c, description).FillWidth().SingleLine().TextColor(t.TextMuted)
				w.launchButton(c, web, blocked)
			})
		}
	})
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
	btn := iconButton(c.Key(key), label, icon, !web && !active).Height(35).Disabled(w.homeTask.busy() || active || blocked)
	if web {
		btn.Tooltip("使用系统默认浏览器打开工作区")
	}
	if w.workspaceMode == officialWorkspaceMode {
		btn.FillWidth()
	} else {
		btn.MinWidth(110)
	}
	if active {
		btn.DimDisabled(false).TextColor(c.Theme().Success).Background(c.Theme().Success.Alpha(.13))
	}
	btn.OnClick(func() { w.openEntry(w.workspaceMode, web) })
}
