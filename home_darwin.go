package main

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"slices"
	"strings"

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

func (w *window) refreshOnOpen() {
	launch := launchWorkspaceOnOpen(os.Args[1:])
	w.job("正在检测本机版本和运行状态…", func() (func(), error) {
		ctx := context.Background()
		prefs := loadEscapePrefs()
		workspace, workspaceErr := inspectEscapePrefs(ctx, prefs)
		preferred := ""
		var extra []string
		if prefs.Source != "" {
			extra = append(extra, prefs.Source)
		}
		if workspace.Running && !launch {
			preferred = prefs.Source
		}
		scan, err := scanMac(ctx, preferred, extra)
		return func() {
			w.extraApps = extra
			w.escape, w.escapeSaved, w.escapeState = prefs, prefs, workspace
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
		}, firstErr(err, workspaceErr)
	})
}

func (w *window) doMacInstance(action string) {
	if w.busy || action == "app" && w.appOpen() || action == "web" && w.webOpen() {
		return
	}
	if action != "stop" && w.buildBlock() != "" {
		w.notice = w.buildBlock()
		return
	}
	p, id, builds := w.path, w.state.Installed, slices.Clone(w.builds)
	progress := map[string]string{"app": "正在启动 APP…", "web": "正在打开网页端…", "stop": "正在停止本地实例…"}[action]
	w.generation++
	w.job(progress, func() (func(), error) {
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
			err = launchMacDesktop(ctx, p)
		case "web":
			var target string
			target, err = officialWorkspaceLink(ctx, p)
			if err == nil {
				err = openMacWeb(ctx, target, officialWorkspaceMode)
			}
		case "stop":
			if _, desktop := processesAt(p, list); desktop {
				return nil, errors.New("请先退出正在运行的 APP")
			}
			err = localInstanceAction(ctx, p, "stop")
		}
		s, checkErr := checkMacInstallation(ctx, p)
		return func() {
			if latest := w.state.Latest; latest != "" {
				s.setLatestMacRelease(latest)
			}
			w.state = s
			if err == nil {
				if action == "web" {
					w.web[officialWorkspaceMode] = true
				}
				if action == "stop" {
					w.web[officialWorkspaceMode] = false
				}
			}
			w.probeLauncher()
		}, firstErr(err, checkErr)
	})
}

//go:embed resources/icon.png
var managerIconPNG []byte

var managerIcon, _ = ui.DecodeBitmap(managerIconPNG)

func (w *window) platformView(c *ui.Context) {
	if w.page == chatPage {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).FillWidth().Padding(12, 22).Gap(16).Children(func() {
				ui.Button(c, "返回启动页").Disabled(w.busy).OnClick(func() {
					w.page, w.notice = homePage, ""
				})
				sectionTitle(c, chatPage)
			})
			ui.Scroll(c.Key("diagnostic")).FillWidth().Grow(1).Children(func() {
				ui.Column(c).FillWidth().Padding(0, 24, 20).Gap(12).Children(func() {
					w.jobStatus(c)
					w.chat(c)
				})
			})
		})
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
		if w.state.Installed == pinnedEscapeSourceIdentity() && w.state.Latest != escapePinnedVersion {
			detail += " 自定义模型仍需 " + escapePinnedVersion + "，请保留该版本。"
		}
		action = func() { w.changeMacInstall("install") }
	case "restore":
		title, detail, label = "恢复上次安装？", "将恢复应用备份，用户数据库保留当前版本。", "确认恢复"
		action = func() { w.changeMacInstall("restore") }
	default:
		return
	}
	open := true
	answer := ui.AlertDialog(c.Key(w.confirm), &open, title, detail, "取消", label)
	if !open {
		w.confirm = ""
	}
	if answer == 1 {
		action()
	}
}

func (w *window) home(c *ui.Context) {
	sp := spacing(c)
	custom := w.workspaceMode == localWorkspaceMode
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
				} else {
					w.openingPanel(c, sp)
				}
				w.managerRow(c)
			})
		})
		ui.Divider(c)
		ui.Row(c).FillWidth().Shrink(0).Background(launchPaper(c)).Justify(ui.Center).Children(func() {
			ui.Row(c).FillWidth().MaxWidth(940).Padding(sp.bar, sp.inset).Gap(10).Children(func() {
				detail := w.launchBlock()
				if detail == "" {
					detail = "请选择打开方式"
					if w.backendRunning() {
						detail = "后台运行中，关闭窗口后仍可继续使用"
					}
					if w.appOpen() && w.webOpen() {
						detail = "APP 和网页端均已打开"
					}
					if w.appOpen() && !w.webOpen() && !custom {
						detail = "APP 运行中，退出后可再次启动"
					}
				}
				w.launchMessage(c, detail)
				if w.backendRunning() {
					if custom {
						ui.Button(c, "停止后台").Disabled(w.busy).OnClick(func() { w.confirm = "stop-workspace" })
					} else {
						ui.Button(c, "停止本地实例").Disabled(w.busy || w.appOpen()).OnClick(func() { w.confirm = "stop-local" })
					}
				}
				if custom {
					if w.escapeState.Unknown {
						ui.Button(c, "刷新状态").Disabled(w.busy).OnClick(w.refreshLocalWorkspace)
					}
					w.launchButton(c, false, false)
					w.launchButton(c, true, false)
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
	case w.appOpen() || w.webOpen():
		status, color = "运行中", t.Success
	case w.backendRunning():
		status, color = "后台运行中", t.Success
	case !w.ready:
		status = "检测中"
	case w.state.DetectedPath == "":
		status = "未安装"
	case !w.state.Installed.Official:
		status, color = "待验证", t.Warning
	case w.workspaceMode == localWorkspaceMode && w.escapeState.Unknown:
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
	if w.notice != "" {
		detail = w.notice
		color = t.Text
	}
	if w.busy {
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
					if ui.Select(c.Key("version-select"), &label, labels).Label("选择启动版本").Width(115).MinWidth(0).Tooltip(s.DetectedPath).Disabled(w.busy).Changed() {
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
			iconButton(c.Key("check"), "检查版本", reloadIcon, false).Disabled(w.busy).OnClick(func() { w.scanInstallations(w.path) })
			ui.Button(c.Key("workspace-source"), "选择应用…").Disabled(w.busy).OnClick(w.pickEscapeSource)
			if missing || installed && s.Available {
				label := "升级安装"
				if missing || !s.Installed.Official {
					label = "安装官方版"
				}
				ui.PrimaryButton(c.Key("install"), label).Disabled(w.busy || s.Running).OnClick(func() {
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
	ui.Button(c.Key("restore"), "恢复上次安装").Disabled(w.busy || w.state.Running).OnClick(func() { w.confirm = "restore" })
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
			ui.Button(c, chatPage).Disabled(w.busy).OnClick(func() { w.page, w.notice = chatPage, "" })
		}
		w.managerUpdateActions(c)
	})
}
func (w *window) openingPanel(c *ui.Context, sp launchSpacing) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(sp.section).Children(func() {
		for _, web := range []bool{false, true} {
			title, description, icon, active := "桌面 APP", "使用所选版本的原生应用", desktopIcon, w.appOpen()
			if web {
				title, description, icon, active = "网页端", "在 Ego Lite 中打开本地服务", browserIcon, w.webOpen()
			}
			card := launchGroup(c).Grow(1).MinWidth(0).Padding(sp.pad+2, 18).Gap(sp.gap + 3)
			if active {
				card.Border(1, t.Success.Alpha(.65)).Background(t.Success.Alpha(.07))
			}
			card.Children(func() {
				ui.Row(c).Gap(8).FillWidth().Children(func() {
					ui.Icon(c, icon).FontSize(t.Rem(1.6)).TextColor(t.Accent)
					ui.Text(c, title).FontSize(t.Rem(1.16)).FontWeight(650)
					ui.Spacer(c)
					if active {
						ui.Badge(c, "已打开").Background(t.Success.Alpha(.15)).TextColor(t.Success).Role(ui.RoleStatus)
					}
				})
				ui.Text(c, description).FillWidth().SingleLine().TextColor(t.TextMuted)
				w.launchButton(c, web, true)
			})
		}
	})
}
func (w *window) launchButton(c *ui.Context, web, wide bool) {
	label, icon, key, active := "启动 APP", playIcon, "workspace-window", w.appOpen()
	if web {
		label, icon, key, active = "启动网页端", browserIcon, "workspace-browser", w.webOpen()
	}
	if active {
		label = "APP 运行中"
		if web {
			label = "网页端运行中"
		}
		icon = checkIcon
	}
	btn := iconButton(c.Key(key), label, icon, !web && !active).Height(35).Disabled(w.busy || active || w.launchBlock() != "")
	if wide {
		btn.FillWidth()
	} else {
		btn.MinWidth(110)
	}
	if active {
		btn.TextColor(c.Theme().Success).Background(c.Theme().Success.Alpha(.13))
	}
	btn.OnClick(func() {
		if w.workspaceMode == localWorkspaceMode {
			w.doLocalWorkspace(web)
		} else if web {
			w.doMacInstance("web")
		} else {
			w.doMacInstance("app")
		}
	})
}
