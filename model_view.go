package main

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

func (w *window) discover() {
	e := w.library.edit
	p, key := e.modelPrefs, e.key.APIKey
	e.ids, e.elapsed = nil, 0
	if e.index >= 0 {
		delete(w.checked, w.library.items[e.index])
		w.syncCatalog(w.library.items[e.index])
	}
	w.job(&w.modelTask, reading, "正在获取模型目录…", func() (func(), error) {
		start := time.Now()
		ids, err := key.ProviderCatalog(context.Background(), p.Base, p.Protocol)
		if err != nil {
			return nil, err
		}
		elapsed := catalogLatency(time.Since(start))
		return func() {
			e.ids, e.elapsed = ids, elapsed
			if p, err := e.normalized(); err == nil && slices.Contains(ids, p.Model) && e.index >= 0 && p == w.library.items[e.index] && w.sessionKeys[p] == key {
				w.recordCheck(p, elapsed)
				w.syncCatalog(p)
			}
			if len(ids) == 1 && strings.TrimSpace(e.Model) == "" {
				e.Model = ids[0]
			}
		}, nil
	})
}

func (w *window) persist(next []modelPrefs) {
	file := w.library.file
	w.job(&w.modelTask, changing, "正在保存模型…", func() (func(), error) {
		if err := saveModels(file, next); err != nil {
			return nil, fmt.Errorf("保存失败。%w", err)
		}
		return func() {
			row := 0
			if e := w.library.edit; e != nil {
				row = e.index
				if row < 0 {
					row = len(next) - 1
				}
			}
			w.retainKeys(next)
			if e := w.library.edit; e != nil && row >= 0 && row < len(next) {
				if p, err := e.normalized(); err == nil && p == next[row] {
					w.rememberKey(p, e.key.APIKey)
					delete(w.checked, p)
					if slices.Contains(e.ids, p.Model) {
						w.recordCheck(p, e.elapsed)
					}
				}
			}
			w.library.items, w.library.edit = next, nil
			w.applyPreferred()
			if len(next) == 0 {
				w.library.begin(-1)
			} else {
				w.modelAnchor = min(row, len(next)-1)
			}
		}, nil
	})
}

// Official 128px application artwork: magpie.icns (ic07) and ChatGPT's
// icon-chatgpt.png. Embedded so the tabs also work offline on every host.
//
//go:embed resources/magpie.png
var magpiePNG []byte

//go:embed resources/chatgpt.png
var chatGPTPNG []byte

var (
	magpieLogo, _  = ui.DecodeBitmap(magpiePNG)
	chatGPTLogo, _ = ui.DecodeBitmap(chatGPTPNG)
	libraryIcon    = lineIcon(`<rect x="3" y="4" width="7" height="16" rx="1.4"/><path d="M3 8h7m-5 9h3"/><rect x="13" y="4" width="7" height="16" rx="1.4"/><path d="M13 8h7m-5 9h3"/>`)
	modelAddIcon   = lineIcon(`<path d="M5 12h14M12 5v14"/>`)
	modelPrevIcon  = lineIcon(`<path d="m15 6-6 6 6 6"/>`)
	modelNextIcon  = lineIcon(`<path d="m9 6 6 6-6 6"/>`)

	modelProbeIcon = lineIcon(`<path d="M3 12h5l3-8 4 16 2-8h4"/>`)
)

// Notices replace the hint rather than pushing controls out of the window.
// Keep long errors selectable and make the full message available on hover.
func modelNotice(c *ui.Context, hint string, task activity) {
	t := c.Theme()
	text, color, role := hint, t.TextMuted, ui.RoleText
	if task.notice != "" {
		text, role = task.notice, ui.RoleStatus
		if task.failed {
			color, role = t.Danger, ui.RoleAlert
		}
	}
	if task.busy() {
		ui.Spinner(c).Label("正在处理")
	} else {
		ui.Icon(c, launchInfoIcon).Size(15, 15).TextColor(color)
	}
	ui.Text(c, text).SingleLine().Grow(1).MinWidth(0).FontSize(13).TextColor(color).Role(role).Selectable().Tooltip(text)
}

func (w *window) preferRow(c *ui.Context, name, hint string, task activity, preferred, disabled bool, save func()) {
	if w.library.loadErr != nil {
		task = activity{notice: "模型库无法读取，请先在模型库中重新读取配置。", failed: true}
	} else if w.modelTask.operation == changing {
		task = w.modelTask
	}
	ui.Row(c).FillWidth().Gap(7).Children(func() {
		modelNotice(c, hint, task)
		label, icon := "设为首选", starIcon
		if preferred {
			label, icon = "已设为首选", checkIcon
		}
		iconButton(c.Key(name), label, icon, false).Shrink(0).Disabled(preferred || disabled || w.library.loadErr != nil).OnClick(save)
	})
}

func (w *window) modelView(c *ui.Context) {
	m, task := &w.library, &w.modelTask
	ui.Row(c).FillWidth().Gap(10).Children(func() {
		ui.Icon(c, modelIcon).Size(18, 18).TextColor(c.Theme().Accent)
		ui.Text(c, modelsPage).Role(ui.RoleHeading).FontSize(16).Bold()
		if w.sourceTab == libraryTab && m.loadErr == nil {
			if m.edit != nil {
				title := "自定义 API"
				if m.edit.index >= 0 {
					title = "编辑 API"
				}
				ui.Text(c, title).FontSize(13).TextColor(c.Theme().TextMuted)
			} else {
				iconButton(c.Key("add-model"), "添加模型", modelAddIcon, false).Disabled(task.busy()).OnClick(func() {
					*task = activity{}
					m.begin(-1)
				})
			}
		}
		ui.Spacer(c)
		tabs := []segmentOption{{label: "模型库", icon: libraryIcon}, {label: "Magpie", logo: magpieLogo}}
		if w.subscription != nil {
			tabs = append(tabs, segmentOption{label: "ChatGPT", logo: chatGPTLogo})
		}
		style := segmentStyle{width: float32(len(tabs))*100 + 4, height: 32}
		iconSegments(c.Key("model-source"), "模型来源", &w.sourceTab, tabs, style).Disabled(task.busy() || w.confirm != "")
	})
	if w.sourceTab == magpieTab {
		w.gatewayView(c)
		return
	}
	if w.showSubscription() {
		w.subscriptionView(c)
		return
	}
	if m.loadErr != nil {
		message := "无法读取模型配置，原文件已保留。" + m.loadErr.Error()
		ui.Text(c, message).FillWidth().MaxLines(3).Tooltip(message).Role(ui.RoleAlert)
		ui.Text(c, m.file).Selectable().SingleLine().FillWidth().Tooltip(m.file)
		iconButton(c, "重新读取", reloadIcon, false).AlignSelf(ui.Start).OnClick(func() {
			*m = loadModels(m.file)
			if w.refreshMenu != nil {
				w.refreshMenu()
			}
		})
		return
	}

	if m.edit != nil {
		w.modelForm(c, m.edit)
		return
	}
	// Keep the selected or newly saved model visible as the page size changes.
	_, height := c.Size()
	perPage := 3
	if height >= 520 {
		perPage = 4
	}
	start := max(0, min(w.modelAnchor, len(m.items)-1)) / perPage * perPage
	ui.Row(c).FillWidth().Gap(7).Children(func() {
		modelNotice(c, "API Key 仅保留到退出管理器。绿点表示模型目录可用。", *task)
		if len(m.items) > perPage {
			toolButton(c, modelPrevIcon, "上一页").Padding(4).Disabled(start == 0 || task.busy()).OnClick(func() { w.modelAnchor = start - perPage })
			ui.Text(c, fmt.Sprintf("%d / %d", 1+start/perPage, 1+(len(m.items)-1)/perPage)).TextColor(c.Theme().TextMuted)
			toolButton(c, modelNextIcon, "下一页").Padding(4).Disabled(start+perPage >= len(m.items) || task.busy()).OnClick(func() { w.modelAnchor = start + perPage })
		}
	})
	ui.Column(c.Key("saved-models")).FillWidth().Grow(1).Role(ui.RoleList).Label("已保存的模型").Dividers(1, c.Theme().Border).Children(func() {
		for i := start; i < min(start+perPage, len(m.items)); i++ {
			p := m.items[i]
			ui.Row(c.Key(p)).Role(ui.RoleListItem).FillWidth().Grow(1).MaxHeight(68).Gap(10).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						if i == 0 {
							ui.Text(c, "首选").TextColor(c.Theme().Accent.Mix(c.Theme().Text, .18)).Bold()
						}
						if w.checkLatency(p) > 0 {
							connectionDot(c)
						}
						ui.Text(c, p.title()).FontSize(15).Bold().SingleLine().Grow(1).MinWidth(0).Tooltip(p.Model)
					})
					if p.Protocol == chatGPTProtocol {
						detail := "ChatGPT 订阅"
						if p.Effort != "" {
							detail += " · " + effortLabel(p.Effort)
						}
						ui.Text(c, detail).TextColor(c.Theme().TextMuted)
					} else {
						label := p.Protocol
						if p.Name != "" {
							label += " · " + p.Model
						}
						ui.Row(c).FillWidth().Gap(5).TextColor(c.Theme().TextMuted).Children(func() {
							ui.Text(c, label).SingleLine().MaxWidthPercent(55).Tooltip(label)
							ui.Text(c, "·")
							ui.Text(c, p.Base).SingleLine().Grow(1).MinWidth(0).Selectable().Tooltip(p.Base)
						})
					}
				})
				ui.Toolbar(c, func() {
					w.modelLaunchAction(c, p)
					if i != 0 {
						toolButton(c, starIcon, "设为首选").Disabled(task.busy()).OnClick(func() {
							next := slices.Clone(m.items)
							copy(next[1:], next[:i])
							next[0] = p
							w.persist(next)
						})
					}
					if toolButton(c, copyIcon, "复制模型 ID").Clicked() {
						c.WriteClipboardThen(p.Model, func(err error) {
							w.toast = "已复制模型 ID"
							if err != nil {
								w.toast = "复制失败，请检查剪贴板权限。"
							}
						})
					}
					if p.Protocol == chatGPTProtocol {
						if s := w.subscription; s != nil {
							toolButton(c, editIcon, "查看 ChatGPT 订阅").Disabled(task.busy() || s.task.busy()).OnClick(func() {
								w.sourceTab = chatGPTTab
								s.selectModel(p.Model, p.Effort)
							})
						}
						toolButton(c, removeIcon, "移除订阅模型").Disabled(task.busy()).OnClick(func() { w.confirm = "remove-subscription" })
						return
					}
					if p.Protocol == magpieProtocol {
						toolButton(c, editIcon, "查看 Magpie 网关").Disabled(task.busy() || w.gateway.task.busy()).OnClick(func() {
							w.sourceTab = magpieTab
							w.gateway.base, w.gateway.model = p.Base, p.Model
							w.gateway.key.clear()
							w.gateway.key.APIKey = w.sessionKeys[p]
							w.scanGateway(false)
						})
						toolButton(c, removeIcon, "移除 Magpie 模型").Disabled(task.busy()).OnClick(func() { w.confirm = "remove-magpie" })
						return
					}
					toolButton(c, editIcon, "编辑模型").Disabled(task.busy()).OnClick(func() {
						*task = activity{}
						m.begin(i)
						m.edit.key.APIKey = w.sessionKeys[p]
					})
				}).Label(p.Model + " 的操作")
			})
		}
	})
	w.ask(c, "remove-subscription", "移除订阅模型？", "仅移除本机模型偏好，ChatGPT 登录和订阅保持不变。", "确认移除", func() {
		w.persist(withoutSource(m.items, chatGPTProtocol))
	})
	w.ask(c, "remove-magpie", "移除 Magpie 模型？", "仅移除本机保存的偏好，保留网关原有配置。", "确认移除", func() {
		w.persist(withoutSource(m.items, magpieProtocol))
	})
}

func toolButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return ui.Button(c.Key(label), "").Label(label).Tooltip(label).Padding(7).Children(func() {
		ui.Icon(c, icon).Size(17, 17)
	})
}

func (w *window) modelForm(c *ui.Context, e *modelEditor) {
	m, task := &w.library, &w.modelTask
	busy := task.busy()
	ui.Column(c.Key("model-form")).FillWidth().Grow(1).Justify(ui.SpaceBetween).Gap(settingsGap(c)).Children(func() {
		row := func(name string, fields func()) {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, name).Width(68)
				fields()
			})
		}
		row("配置名称", func() {
			ui.TextInput(c.Key("provider-name"), &e.Name).Label("配置名称").Grow(1).MinWidth(0).Placeholder("选填，默认显示模型 ID").Disabled(busy)
			ui.Text(c, "API 类型").MarginStart(6)
			if ui.Select(c.Key("protocol"), &e.Protocol, []string{localmodel.OpenAI, localmodel.Responses, localmodel.Anthropic}).Label("API 类型").Width(218).Disabled(busy).Changed() {
				e.key.clear()
				e.ids, e.elapsed, *task = nil, 0, activity{}
			}
		})
		row("Base URL", func() {
			if ui.TextInput(c.Key("endpoint"), &e.Base).Label("Base URL").Placeholder("https://api.example.com/v1").Grow(1).MinWidth(0).Disabled(busy).Changed() {
				e.key.clear()
				e.ids, e.elapsed, *task = nil, 0, activity{}
			}
		})
		row("API Key", func() {
			if e.key.field(c, "catalog-key", busy).Changed() {
				e.ids, e.elapsed, *task = nil, 0, activity{}
			}
			fetch := "获取模型"
			if len(e.ids) > 0 {
				fetch = "刷新目录"
			}
			iconButton(c.Key("fetch"), fetch, reloadIcon, false).Disabled(busy || strings.TrimSpace(e.Base) == "").OnClick(w.discover)
		})
		row("模型 ID", func() {
			if e.modelField(c, busy) && task.failed {
				*task = activity{}
			}
		})
		ui.Row(c).FillWidth().Gap(7).Children(func() {
			if task.notice == "" && len(e.ids) != 0 {
				connectionStatus(c, e.elapsed, fmt.Sprintf("已获取 %d 个模型", len(e.ids)))
			} else {
				modelNotice(c, "支持 HTTPS 或本机 HTTP，API Key 仅在本次运行中使用。", *task)
			}
		})
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			if e.index >= 0 {
				iconButton(c.Key("remove"), "移除模型", removeIcon, false).Disabled(busy).OnClick(func() { w.confirm = "remove-model" })
			}
			ui.Spacer(c)
			if len(m.items) > 0 {
				ui.Button(c.Key("cancel"), "取消").Disabled(busy).OnClick(func() { m.edit = nil; *task = activity{} })
			}
			unchanged := e.index >= 0 && e.modelPrefs == m.items[e.index] && e.key.APIKey == w.sessionKeys[e.modelPrefs]
			invalid := strings.TrimSpace(e.Model) == "" || strings.TrimSpace(e.Base) == ""
			iconButton(c.Key("save"), "保存模型", checkIcon, true).Disabled(busy || unchanged || invalid).OnClick(func() {
				next, err := m.updated()
				if err != nil {
					*task = activity{failed: true, notice: err.Error()}
					return
				}
				w.persist(next)
			})
		})
	})
	if e.index >= 0 {
		w.ask(c, "remove-model", "移除模型？", "只移除本机保存的配置，不会删除服务中的模型。", "确认移除", func() {
			w.persist(slices.Delete(slices.Clone(m.items), e.index, e.index+1))
		})
	}
}

// Autocomplete only suggests after typing, while Combobox discards custom
// values. Use the same native base so an empty query can browse the catalog.
func (e *modelEditor) modelField(c *ui.Context, busy bool) bool {
	t := c.Theme()
	cb := ui.ComboboxBase(c.Key("model-id"), &e.Model)
	in := cb.Input.Label("模型 ID").AutoComplete(ui.AutoCompleteList).Placeholder("手动输入或从目录选择").Grow(1).MinWidth(0).Disabled(busy)
	in.Padding(t.Space(1.5), t.Space(2.5)).Radius(t.Radius).Background(t.Surface).Border(1, t.Border)
	if in.Focused() {
		in.BorderColor(t.Accent)
	}
	cb.Popup(func(panel ui.Element) {
		if len(e.ids) == 0 || busy {
			return
		}
		panel.Width(in.Bounds().W).Background(t.Background).Radius(t.Radius).Border(1, t.Border).Padding(4)
		query := ""
		if cb.Filtering() {
			query = strings.ToLower(strings.TrimSpace(e.Model))
		}
		ui.Scroll(c).Scrollbars(false).FillWidth().MaxHeight(180).Children(func() {
			shown := 0
			for _, id := range e.ids {
				if query != "" && !strings.Contains(strings.ToLower(id), query) {
					continue
				}
				if shown == 50 {
					ui.Text(c, "输入更多字符以缩小范围").TextColor(t.TextMuted).Padding(6, 10)
					break
				}
				item := cb.Item(id).FillWidth().Padding(6, 10).Radius(t.Radius)
				if item.Highlighted() {
					item.Background(t.Accent).TextColor(t.AccentText)
				}
				item.Children(func() { ui.Text(c, id).SingleLine().Grow(1).Tooltip(id) })
				shown++
			}
		})
	})
	if id, ok := cb.Chosen(); ok {
		e.Model = id
		return true
	}
	return in.Changed()
}
