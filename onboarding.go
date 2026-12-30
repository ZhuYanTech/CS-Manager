package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type installFlow struct {
	active, succeeded bool
	percent           int
	detail            string
	started           time.Time
}

func (w *window) beginInstall() {
	if w.homeTask.busy() || w.managerTask.operation == changing || !w.ready {
		return
	}
	target, before := w.path, w.state
	w.setup = installFlow{active: true, detail: "正在准备安装"}
	w.job(&w.homeTask, changing, w.setup.detail, func() (func(), error) {
		complete := false
		msg, err := installPinned(context.Background(), target, before, func(n int, label string) {
			if n == 100 {
				complete = true
			}
			w.post(func() {
				if w.setup.active {
					w.setup.percent = max(w.setup.percent, min(n, 99))
					w.setup.detail = label
				}
			})
		})
		if err != nil {
			return func() { w.setup = installFlow{} }, err
		}
		apply, checkErr := scanAfterInstall(target)
		return func() {
			w.setup = installFlow{}
			if apply != nil {
				apply(w)
			}
			if checkErr != nil {
				w.ready = false
				return
			}
			if !complete {
				w.homeTask.notice = msg
				return
			}
			if w.state.scienceReady() {
				w.setup = installFlow{succeeded: true, percent: 100}
				w.onModeSelected()
			} else {
				w.homeTask.failed = true
				w.homeTask.notice = "未检测到兼容的安装，请重新检测。"
			}
		}, checkErr
	})
}

// Never infer compatibility just from the presence of a file.
func (w *window) installView(c *ui.Context) bool {
	t := c.Theme()
	if w.setup.succeeded {
		if w.setup.started.IsZero() {
			w.setup.started = c.Now()
		}
		elapsed := c.Now().Sub(w.setup.started)
		if elapsed < 1550*time.Millisecond {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, checkIcon).Size(22, 22).TextColor(t.Success)
				ui.Text(c, "安装成功 · "+scienceVersion).TextColor(t.Success).FontSize(17).Bold().Role(ui.RoleStatus)
			})
			if c.Preferences().ReduceMotion {
				c.After(1550*time.Millisecond - elapsed)
			} else {
				c.After(16 * time.Millisecond)
			}
			return true
		}
		w.setup = installFlow{}
	}
	if w.setup.active {
		ui.Column(c).FillWidth().MaxWidth(405).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, w.setup.detail).Grow(1).LineHeight(1.4).Role(ui.RoleStatus)
				ui.Text(c, fmt.Sprintf("%d%%", w.setup.percent)).Bold().TextColor(t.Accent)
			})
			ui.Progress(c, float64(w.setup.percent)/100).FillWidth().Height(7).Label("安装进度")
		})
		return true
	}
	if !w.ready {
		w.homeTask.feedback(c)
		if !w.homeTask.busy() {
			footerButton(c.Key("rescan"), "重新检测", reloadIcon, false).OnClick(w.checkHome)
		}
		return true
	}
	if w.state.scienceReady() {
		return false
	}
	s := w.state
	label, title, button := "一键安装", "本机尚未安装 Claude Science", "确认安装"
	detail := "将安装 Claude Science " + scienceVersion + "。"
	enabled := true
	current := s.Installed.Version
	switch {
	case s.WSLStage == "restart":
		title = restartMessage
		enabled = false
	case s.WSLPending != "":
		title = "Windows 部署尚未完成"
		label = "继续部署"
	case current != "":
		order, err := compareVersions(current, scienceVersion)
		if err != nil || order >= 0 {
			title = "仅支持官方独立版 " + scienceVersion + "，无法自动替换当前安装。"
			enabled = false
		} else {
			title = "检测到旧版 " + current + "，请更新至 " + scienceVersion
			label, button = "一键更新", "确认更新"
			detail = "将 Claude Science 从 " + current + " 更新到 " + scienceVersion + "，保留项目数据。"
		}
	case s.DetectedPath != "" && s.WSLStage == "":
		title = "无法验证本机安装，请检查后重新检测。"
		enabled = false
	}
	switch s.WSLStage {
	case "enable":
		detail += " 需要启用 WSL2 并安装 Ubuntu，可能需要重启 Windows。"
	case "distro":
		detail += " 将安装 Ubuntu 24.04，请按提示创建 Linux 用户。"
	case "available":
		detail += " 目标发行版为 " + w.path + "。"
	}
	if s.Running {
		title = "请先退出旧版并停止后台，再更新到 " + scienceVersion
	}
	ui.Text(c, title).TextAlign(ui.Center).FontSize(15).Role(ui.RoleStatus)
	ui.Row(c).AlignItems(ui.Center).Gap(9).Children(func() {
		if enabled {
			footerButton(c.Key("install"), label, updateIcon, true).Disabled(s.Running || w.homeTask.busy() || w.managerTask.operation == changing).OnClick(func() { w.confirm = "install" })
		}
		footerButton(c.Key("rescan"), "重新检测", reloadIcon, false).Disabled(w.homeTask.busy()).OnClick(w.checkHome)
		w.installExtras(c)
	})
	if w.homeTask.notice != "" {
		w.homeTask.feedback(c)
	}
	w.ask(c, "install", label+" Claude Science？", detail, button, w.beginInstall)
	return true
}

func (w *window) confetti(c *ui.Context) {
	if !w.setup.succeeded || c.Preferences().ReduceMotion || w.setup.started.IsZero() {
		return
	}
	t := c.Now().Sub(w.setup.started).Seconds()
	colors := []ui.Color{ui.Hex("#CC704E"), ui.Hex("#298970"), ui.Hex("#756DB6"), ui.Hex("#DEAB42"), ui.Hex("#5799CB")}
	ui.Box(c.Key("confetti")).Absolute().Left(0).Top(0).Fill().PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, 0, func() {
			for i := 0; i < 72; i++ {
				u := t - float64(i%7)*.025
				if u < 0 || u > 1.4 {
					continue
				}
				dir := float64(i%2*2 - 1)
				x := r.X + r.W/2 + float32(dir*(75+float64(i*29%228)*u)+9*math.Sin(7*u+float64(i)))
				y := r.Y + r.H*.56 + float32(390*u*u-(320+float64(i*31%230))*u)
				spin := float64(i) + u*10
				p.Line(x, y, x+float32(7*math.Cos(spin)), y+float32(8*math.Sin(spin)), 3, colors[i%len(colors)].Alpha(float32(min(1., (1.4-u)*3))))
			}
		})
	})
}
