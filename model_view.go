package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

func (w *window) discover() {
	e := w.library.edit
	p, key := e.modelPrefs, e.key.APIKey
	key.Mode = localmodel.XAPIKey
	if p.Protocol == localmodel.OpenAI {
		key.Mode = localmodel.Bearer
	}
	e.ids = nil
	w.job(&w.modelTask, reading, "正在获取模型目录…", func() (func(), error) {
		ids, err := key.Catalog(context.Background(), p.Base, p.Protocol)
		if err != nil {
			return nil, err
		}
		return func() {
			e.ids = ids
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
			w.library.items, w.library.edit = next, nil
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
	ui.Row(c).FillWidth().Children(func() {
		heading(c, modelsPage)
		if m.edit == nil && m.loadErr == nil {
			ui.PrimaryButton(c.Key("add-model"), "添加模型").Disabled(task.busy()).OnClick(func() {
				*task = activity{}
				m.begin(-1)
			})
		}
	})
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
	ui.Text(c, "模型配置保存在本机，API Key 仅用于本次获取目录。").FillWidth().LineHeight(1.5).TextColor(c.Theme().TextMuted)
	if m.edit != nil {
		w.modelForm(c, m.edit)
		return
	}
	task.feedback(c)
	ui.List(c.Key("saved-models"), &w.modelList, len(m.items), func(i int) {
		p := m.items[i]
		ui.Column(c.Key(p)).FillWidth().Children(func() {
			if i != 0 {
				ui.Divider(c)
			}
			ui.Row(c).FillWidth().Gap(12).Padding(14, 6, 14, 0).Children(func() {
				ui.Column(c).Grow(1).Gap(5).Children(func() {
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						if i == 0 {
							ui.Text(c, "首选").TextColor(c.Theme().Accent.Mix(c.Theme().Text, .18)).Bold()
						}
						ui.Text(c, p.Model).FontSize(16).Bold().SingleLine().Grow(1).Tooltip(p.Model)
					})
					ui.Text(c, p.Protocol)
					ui.Text(c, p.Base).SingleLine().FillWidth().Selectable().Tooltip(p.Base).TextColor(c.Theme().TextMuted)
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
					toolButton(c, editIcon, "编辑模型").Disabled(task.busy()).OnClick(func() {
						*task = activity{}
						m.begin(i)
					})
				}).Label(p.Model + " 的操作")
			})
		})
	}).Grow(1).FillWidth().Label("已保存的模型")
}

func toolButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return ui.Button(c.Key(label), "").Label(label).Tooltip(label).Padding(7).Children(func() {
		ui.Icon(c, icon).Size(17, 17)
	})
}

func (w *window) modelForm(c *ui.Context, e *modelEditor) {
	m, task := &w.library, &w.modelTask
	busy := task.busy()
	label := "添加模型"
	if e.index >= 0 {
		label = "编辑模型"
	}
	ui.Column(c.Key("model-form")).FillWidth().Gap(12).Children(func() {
		ui.Text(c, label).FontSize(17).Bold()
		row := func(name string, fields func()) {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, name).Width(68)
				fields()
			})
		}
		row("接口协议", func() {
			if ui.Select(c.Key("protocol"), &e.Protocol, []string{localmodel.Anthropic, localmodel.OpenAI}).Label("接口协议").Grow(1).Disabled(busy).Changed() {
				e.key.clear()
				e.ids, *task = nil, activity{}
			}
		})
		row("本机地址", func() {
			if ui.TextInput(c.Key("endpoint"), &e.Base).Label("本机地址").Placeholder("http://127.0.0.1:3425/v1").Grow(1).Disabled(busy).Changed() {
				e.key.clear()
				e.ids, *task = nil, activity{}
			}
		})
		row("API Key", func() {
			if e.key.field(c, "catalog-key", busy).Changed() {
				e.ids, *task = nil, activity{}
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
			ui.Text(c, fmt.Sprintf("已获取 %d 个模型，点击模型 ID 查看或搜索。", len(e.ids))).Role(ui.RoleStatus).TextColor(c.Theme().TextMuted)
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
			unchanged := e.index >= 0 && e.modelPrefs == m.items[e.index]
			ui.PrimaryButton(c.Key("save"), "保存模型").Disabled(busy || unchanged || strings.TrimSpace(e.Model) == "" || strings.TrimSpace(e.Base) == "").OnClick(func() {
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
	in := cb.Input.Label("模型 ID").AutoComplete(ui.AutoCompleteList).Placeholder("手动输入或从目录选择").Grow(1).Disabled(busy)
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
