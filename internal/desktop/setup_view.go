package desktop

import (
	"fmt"
	"slices"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"github.com/egoist/mygo/ui"
)

func (w *window) preparingWindows() bool {
	return w.state.WSLStage != "" && (!w.ready || w.setup.active || !w.state.WindowsReady())
}

// The environment belongs to the Windows account, independently of the two
// launch modes. The first render and a pending restart use this same page.
func (w *window) preparationPage(c *ui.Context) {
	c.SetTheme(launcherTheme(c, true))
	t := c.Theme()
	target := w.path
	if target == "" {
		target = science.DefaultDistro
	}
	gap := settingsGap(c)
	ui.Column(c.Key("windows-setup")).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		launcherBackdrop(c, localWorkspaceMode)
		ui.Column(c).FillWidth().MaxWidth(510).Gap(gap + 5).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(13).Children(func() {
				ui.Image(c, managerIcon).Size(50, 50)
				ui.Column(c).Gap(3).Children(func() {
					ui.Text(c, "环境准备").FontSize(23).Bold().Role(ui.RoleHeading)
					ui.Text(c, "三项检查通过后，自动进入 CS Manager 主界面").FontSize(13).TextColor(t.TextMuted)
				})
				ui.Spacer(c)
				w.appearanceToggle(c)
			})
			launchGroup(c.Key("steps")).Padding(5, 17).Children(func() {
				w.preparationSteps(c, target)
			})
			w.preparationActions(c, target)
		})
	})
}

func (w *window) preparationSteps(c *ui.Context, target string) {
	s, t := w.state, c.Theme()
	phase := 0
	if w.setup.active || w.homeTask.operation == reading {
		switch {
		case w.setup.percent >= science.CheckScience:
			phase = 2
		case w.setup.percent >= science.CheckUbuntu:
			phase = 1
		}
	} else if s.WSLStage == "distro" || s.WSLStage == "available" {
		phase = 1
		if s.WSLEnv[target] == "ready" {
			phase = 2
		}
	}
	labels := []string{"WSL2", target, "Claude Science " + science.Version}
	if target == science.DefaultDistro {
		labels[1] = "Ubuntu 24.04"
	}
	states := []string{"待启用", "待安装", "待安装"}
	switch s.WSLEnv[target] {
	case "missing":
		states[1] = "待补齐依赖"
	case "user", "unavailable":
		states[1] = "待初始化"
		if !wsl.CanInitialize(target) {
			states[1] = "不可用"
		}
	case "unsupported":
		states[1] = "不可用"
	}
	if s.Installed.Version != "" && s.Installed.Version != science.Version {
		states[2] = "版本 " + s.Installed.Version
	}
	for i, label := range labels {
		if i > 0 {
			ui.Box(c).FillWidth().Height(1).Background(t.Border.Alpha(.55))
		}
		ui.Row(c.Key(i)).FillWidth().Height(51).AlignItems(ui.Center).Gap(12).Children(func() {
			text, color := states[i], t.TextMuted
			active := i == phase
			switch {
			case i < phase:
				text, color = "已就绪", t.Success
			case !active:
				text = "等待中"
			case w.setup.active:
				text, color = "准备中", t.Accent
			case w.homeTask.busy() || s.WSLStage == "checking" && !w.homeTask.failed:
				text, color = "检测中", t.Accent
			case w.homeTask.failed:
				text, color = "未完成", t.Danger
			case s.WSLStage == "restart":
				text, color = "等待重启", t.Warning
			default:
				color = t.Accent
			}
			switch {
			case i < phase:
				ui.Icon(c, launchReadyIcon).Size(24, 24).TextColor(color)
			case active && w.homeTask.busy():
				ui.Spinner(c).Size(24, 24).Label(text)
			default:
				ui.Box(c).Size(24, 24).Radius(12).Border(1, color.Alpha(.6)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprint(i+1)).FontSize(13).TextColor(color)
				})
			}
			choices := s.WSLLinux
			if i == 1 && len(choices) > 0 && s.WSLPending == "" && !w.homeTask.busy() && !slices.Contains(choices, science.DefaultDistro) {
				choices = append(slices.Clone(choices), science.DefaultDistro)
			}
			if i == 1 && len(choices) > 1 && s.WSLPending == "" && !w.homeTask.busy() {
				if ui.Select(c.Key("target"), &w.path, choices).Label("WSL2 发行版").Width(258).Disabled(w.confirm != "").Changed() {
					w.syncDistro()
					w.homeTask = activity{}
				}
				ui.Spacer(c)
			} else {
				ui.Text(c, label).FontSize(15).FontWeight(550).Grow(1).MinWidth(0).SingleLine().Tooltip(label)
			}
			ui.Text(c, text).SingleLine().MaxWidth(145).Tooltip(text).TextColor(color).FontSize(13)
		})
	}
}

func (w *window) preparationActions(c *ui.Context, target string) {
	s, t := w.state, c.Theme()
	action, detail := "开始准备", "将自动安装并初始化 Ubuntu 24.04，然后安装 Claude Science。"
	if s.WSLStage == "enable" {
		detail = "将启用 WSL2 并安装 Ubuntu 和 Claude Science。可能需要管理员授权和重启。"
	}
	if s.WSLStage == "available" {
		detail = "将在所选发行版中检查依赖，安装并验证 Claude Science。"
	}
	if s.WSLPending != "" {
		action = "继续准备"
	}
	switch current := s.Installed.Version; {
	case current == science.Version:
		action, detail = "修复环境", "将检查运行依赖，保留已有的 Claude Science 和项目。"
	case current != "":
		action, detail = "更新版本", "将更新 Claude Science，保留已有项目。"
		if order, err := versions.Compare(current, science.Version); err != nil || order >= 0 {
			action, detail = "", "无法自动替换当前版本，请选择其他发行版。"
		}
	}
	switch {
	case s.WSLStage == "restart":
		action, detail = "", science.RestartMessage
	case s.WSLStage == "distro" && target != science.DefaultDistro:
		action, detail = "", "未找到已选发行版，请重新检测或取消准备后选择其他发行版。"
	case s.Running:
		action, detail = "", "请先保存工作并停止 Claude Science 后台。"
	case s.WSLEnv[target] == "user" || s.WSLEnv[target] == "unavailable":
		if wsl.CanInitialize(target) {
			detail = "将自动初始化 Ubuntu 并安装 Claude Science，无需输入用户名或密码。"
		} else {
			action, detail = "", "当前发行版没有可用的普通用户，请选择 Ubuntu 24.04 自动准备。"
		}
	case s.WSLEnv[target] == "unsupported":
		action, detail = "", "请选择支持 apt 的 Ubuntu 或 Debian，或安装 Ubuntu 24.04。"
	}
	if w.homeTask.notice != "" {
		detail = w.homeTask.notice
	}
	if w.setup.active {
		detail = w.setup.detail
	}
	color, role := t.TextMuted, ui.RoleStatus
	if w.homeTask.failed {
		color, role = t.Danger.Mix(t.Text, .2), ui.RoleAlert
		if action != "" {
			action = "重试"
		}
	}
	if w.feedbackText != "" {
		detail = w.feedbackText
	}
	ui.Text(c.Key("detail"), detail).FillWidth().MinHeight(40).MaxLines(3).LineHeight(1.4).
		FontSize(14).TextColor(color).Role(role).Tooltip(detail).Selectable()
	ui.Row(c).FillWidth().Height(38).AlignItems(ui.Center).Gap(9).Children(func() {
		if w.homeTask.busy() {
			value := -1.
			if w.setup.active && w.setup.percent >= science.CheckScience {
				value = float64(w.setup.percent) / 100
			}
			ui.Progress(c, value).Grow(1).Height(6).Label("环境准备进度")
			if value >= 0 {
				ui.Text(c, fmt.Sprintf("%d%%", w.setup.percent)).TextColor(t.Accent).Bold()
			}
			return
		}
		if s.WSLPending != "" || s.WSLStage == "invalid" {
			ui.Button(c.Key("cancel"), "取消准备").Radius(10).Height(38).OnClick(func() { w.doWSL("cancel", w.path) })
		}
		ui.Spacer(c)
		footerButton(c.Key("rescan"), "重新检测", reloadIcon, false).OnClick(w.checkHome)
		if s.Running {
			footerButton(c.Key("stop"), "停止 CS 后台", stopIcon, true).OnClick(func() { w.confirm = "stop-setup" })
		} else if w.ready && action != "" {
			footerButton(c.Key("prepare"), action, updateIcon, true).Disabled(w.managerTask.operation == changing).OnClick(w.beginInstall)
		}
	})
	w.ask(c, "stop-setup", "停止后台？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() { w.doWSL("stop", w.path) })
}
