package main

import (
	"context"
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
				w.modelList.ScrollTo(min(row, len(next)-1), ui.Start)
			}
		}, nil
	})
}

func (w *window) modelView(c *ui.Context) {
	m, task := &w.library, &w.modelTask
	ui.Row(c).FillWidth().Gap(10).Children(func() {
		ui.Text(c, modelsPage).Role(ui.RoleHeading).FontSize(16).Bold().Grow(1)
		tabs := []string{"模型库", "Magpie"}
		if w.subscription != nil {
			tabs = append(tabs, "ChatGPT")
		}
		ui.Segmented(c.Key("model-source"), &w.sourceTab, tabs...).Label("模型来源").Disabled(task.busy() || w.confirm != "")
		if w.sourceTab == libraryTab && m.edit == nil && m.loadErr == nil {
			ui.PrimaryButton(c.Key("add-model"), "添加模型").Disabled(task.busy()).OnClick(func() {
				*task = activity{}
				m.begin(-1)
			})
		}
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
		ui.Text(c, "无法读取模型配置，原文件已保留。"+m.loadErr.Error()).FillWidth().Role(ui.RoleAlert)
		ui.Text(c, m.file).Selectable().FillWidth()
		ui.Button(c, "重新读取").AlignSelf(ui.Start).OnClick(func() {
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
	ui.Text(c, "API Key 仅保留到退出管理器。绿点表示模型目录可用。").FillWidth().TextColor(c.Theme().TextMuted)
	task.feedback(c)
	// The settings page scrolls as a whole, but a large library must still
	// leave the update controls reachable without traversing every model.
	var listHeight float32
	for _, p := range m.items {
		listHeight += 55
		if p.Protocol != chatGPTProtocol {
			listHeight += 19
		}
		if listHeight >= 218 {
			break
		}
	}
	ui.List(c.Key("saved-models"), &w.modelList, len(m.items), func(i int) {
		p := m.items[i]
		ui.Column(c.Key(p)).FillWidth().Children(func() {
			if i != 0 {
				ui.Divider(c)
			}
			ui.Row(c).FillWidth().Gap(10).Padding(8, 2, 8, 0).Children(func() {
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
						ui.Text(c, label).SingleLine().FillWidth().Tooltip(label)
						ui.Text(c, p.Base).SingleLine().FillWidth().Selectable().Tooltip(p.Base).TextColor(c.Theme().TextMuted)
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
		})
	}).Height(min(listHeight, 218)).FillWidth().Label("已保存的模型")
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
	label := "自定义 API"
	if e.index >= 0 {
		label = "编辑 API"
	}
	ui.Column(c.Key("model-form")).FillWidth().Gap(6).Children(func() {
		ui.Text(c, label).FontSize(14).Bold()
		row := func(name string, fields func()) {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, name).Width(78)
				fields()
			})
		}
		row("配置名称", func() {
			ui.TextInput(c.Key("provider-name"), &e.Name).Label("配置名称").Grow(1).MinWidth(0).Placeholder("选填，默认显示模型 ID").Disabled(busy)
		})
		row("API 类型", func() {
			if ui.Select(c.Key("protocol"), &e.Protocol, []string{localmodel.OpenAI, localmodel.Responses, localmodel.Anthropic}).Label("API 类型").Grow(1).MinWidth(0).Disabled(busy).Changed() {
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
			ui.Button(c.Key("fetch"), fetch).Disabled(busy || strings.TrimSpace(e.Base) == "").OnClick(w.discover)
		})
		row("模型 ID", func() {
			if e.modelField(c, busy) && task.failed {
				*task = activity{}
			}
		})
		if task.notice != "" {
			task.feedback(c)
		} else if len(e.ids) != 0 {
			connectionStatus(c, e.elapsed, fmt.Sprintf("已获取 %d 个模型", len(e.ids)))
		} else {
			ui.Text(c, "支持 HTTPS 或本机 HTTP，API Key 仅在本次运行中使用。").FillWidth().TextColor(c.Theme().TextMuted)
		}
		ui.Divider(c)
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			if e.index >= 0 {
				ui.Button(c.Key("remove"), "移除模型").Disabled(busy).OnClick(func() { w.confirm = "remove-model" })
			}
			ui.Spacer(c)
			if len(m.items) > 0 {
				ui.Button(c.Key("cancel"), "取消").Disabled(busy).OnClick(func() { m.edit = nil; *task = activity{} })
			}
			unchanged := e.index >= 0 && e.modelPrefs == m.items[e.index] && e.key.APIKey == w.sessionKeys[e.modelPrefs]
			invalid := strings.TrimSpace(e.Model) == "" || strings.TrimSpace(e.Base) == ""
			ui.PrimaryButton(c.Key("save"), "保存模型").Disabled(busy || unchanged || invalid).OnClick(func() {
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
		ui.Scroll(c).FillWidth().MaxHeight(180).Children(func() {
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
