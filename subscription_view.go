package main

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/egoist/mygo/ui"
)

var removeIcon = navIcon("M4 7h16M9 7V4h6v3M6 7l1 14h10l1-14M10 11v6M14 11v6")

func (s *subscriptionSource) planLabel() string {
	p := s.catalog.Plan
	switch p {
	case "prolite":
		return "Pro Lite"
	case "promax":
		return "Pro Max"
	case "", "unknown":
		return "未提供"
	default:
		return strings.ToUpper(p[:1]) + strings.ReplaceAll(p[1:], "_", " ")
	}
}

func effortLabel(e string) string {
	switch e {
	case "none":
		return "关闭"
	case "minimal":
		return "最低"
	case "low":
		return "低"
	case "medium":
		return "中"
	case "high":
		return "高"
	case "xhigh":
		return "很高"
	case "max":
		return "最高"
	case "ultra":
		return "超高"
	case "persistent":
		return "持续"
	case "":
		return "模型默认"
	default:
		return e
	}
}

func limitLabel(l chatgpt.Limit) string {
	n := l.Minutes
	switch {
	case n%1440 == 0:
		return fmt.Sprintf("%d 天", n/1440)
	case n%60 == 0:
		return fmt.Sprintf("%d 小时", n/60)
	default:
		return fmt.Sprintf("%d 分钟", n)
	}
}

func (w *window) subscriptionView(c *ui.Context) {
	s, t := w.subscription, c.Theme()
	busy := s.task.busy() || w.modelTask.busy() || w.confirm != ""
	connected := len(s.catalog.Models) != 0
	ui.Column(c.Key("subscription")).FillWidth().Gap(9).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Padding(10).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, "ChatGPT 账号").FontSize(15).Bold()
					if connected {
						connectionStatus(c, s.elapsed, fmt.Sprintf("%s · %d 个模型", s.planLabel(), len(s.catalog.Models)))
					} else {
						hint := "通过本机 ChatGPT 或 Codex 连接"
						switch runtime.GOOS {
						case "windows":
							hint = "使用 Windows 主机登录，无需在 WSL2 登录"
						case "linux":
							hint = "使用当前 Linux 用户的 Codex 登录"
						}
						ui.Text(c, hint).TextColor(t.TextMuted)
					}
				})
				if s.cancel != nil {
					ui.Button(c.Key("subscription-stop"), "取消").OnClick(s.cancel)
				} else {
					ui.Button(c.Key("subscription-test"), "测试连接").Disabled(busy).OnClick(func() { w.refreshSubscription(false) })
				}
			})
			if !connected {
				return
			}
			ui.Divider(c)
			if len(s.catalog.Limits) == 0 {
				ui.Text(c, "暂时无法获取额度，可稍后重试。").TextColor(t.TextMuted)
			}
			for _, l := range s.catalog.Limits {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					label := fmt.Sprintf("%s · 剩余 %d%%", limitLabel(l), 100-l.UsedPercent)
					ui.Text(c, label).Width(126).SingleLine().Tooltip(label)
					ui.Progress(c, float64(100-l.UsedPercent)/100).Label(label).Grow(1).Height(5)
					if l.ResetsAt > 0 {
						ui.Text(c, time.Unix(l.ResetsAt, 0).Local().Format("01/02 15:04 重置")).TextColor(t.TextMuted)
					}
				})
			}
		})
		if !connected {
			s.task.feedback(c)
			return
		}
		ids := make([]string, len(s.catalog.Models))
		for i, m := range s.catalog.Models {
			ids[i] = m.ID
		}
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, "模型").Width(74)
			picker := ui.Select
			if len(ids) > 10 {
				picker = ui.Combobox
			}
			if picker(c.Key("subscription-model"), &s.model, ids).Label("订阅模型").Grow(1).MinWidth(0).Disabled(busy).Changed() {
				s.selectModel(s.model, "")
			}
		})
		m := s.current()
		if len(m.Efforts) > 0 {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, "推理强度").Width(74)
				options := make([]string, 0, len(m.Efforts)+1)
				values := m.Efforts
				if m.DefaultEffort == "" {
					values = append([]string{""}, values...)
				}
				for _, e := range values {
					options = append(options, effortLabel(e))
				}
				label := effortLabel(s.effort)
				if ui.Select(c.Key("subscription-effort"), &label, options).Label("推理强度").Grow(1).MinWidth(0).Disabled(busy).Changed() {
					if i := slices.Index(options, label); i >= 0 {
						s.effort = values[i]
						s.task = activity{}
					}
				}
			})
		}
		note := "通过本机 Codex 读取账号和模型目录，测速不会发送对话。"
		switch runtime.GOOS {
		case "windows":
			note = "使用 Windows 主机的 Codex 登录。测速不会发送对话。"
		case "linux":
			note = "使用 Linux 主机的 Codex 登录。测速不会发送对话。"
		}
		ui.Text(c, note).FillWidth().LineHeight(1.45).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Spacer(c)
			preferred := len(w.library.items) > 0 && w.library.items[0] == s.preference()
			label := "设为首选"
			if preferred {
				label = "已设为首选"
			}
			ui.Button(c.Key("subscription-prefer"), label).Disabled(preferred || busy || m.ID == "" || w.library.loadErr != nil).OnClick(w.preferSubscription)

		})
		s.task.feedback(c)
		if w.library.loadErr != nil {
			ui.Text(c, "模型库无法读取，请先在模型库中重新读取配置。").FillWidth().Role(ui.RoleAlert)
		} else if w.modelTask.operation == changing {
			w.modelTask.feedback(c)
		}
	})
}
