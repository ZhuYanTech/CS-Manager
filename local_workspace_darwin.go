package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func escapeSourceDialogOptions(parent *mygo.Window) mygo.OpenDialogOptions {
	// AppKit presents application bundles as files. Extension filters can exclude them.
	return mygo.OpenDialogOptions{
		Parent: parent, Title: "选择 Claude Science 应用",
		ButtonLabel: "选择应用", DefaultPath: "/Applications",
	}
}

func appPickerPath(paths []string, err error) (string, error) {
	if err != nil {
		return "", errors.New("无法打开应用选择器")
	}
	if len(paths) == 0 {
		return "", nil
	}
	path := filepath.Clean(paths[0])
	if len(paths) != 1 || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".app") {
		return "", errors.New("请选择完整的 Claude Science 应用包")
	}
	return path, nil
}

func (w *window) pickEscapeSource() {
	w.job(&w.homeTask, changing, "请选择官方 Claude Science 应用…", func() (func(), error) {
		path, err := appPickerPath(mygo.Dialog.Open(escapeSourceDialogOptions(w.win)))
		if err != nil || path == "" {
			return nil, err
		}
		id, err := identifyApp(path)
		if err != nil || !id.Official {
			return nil, errors.New("请选择通过官方签名校验的 Claude Science 应用")
		}
		return func() {
			if !slices.Contains(w.extraApps, path) {
				w.extraApps = append(w.extraApps, path)
			}
			w.scanInstallations(path)
		}, nil
	})
}

func (w *window) modelLaunchAction(c *ui.Context, p modelPrefs) {
	if p.Protocol != localmodel.Anthropic {
		return
	}
	base, err := canonicalEscapeBase(p.Base)
	if err != nil {
		return
	}
	toolButton(c, desktopIcon, "用于自定义启动").Disabled(w.homeTask.busy() || w.modelTask.busy()).OnClick(func() {
		w.page = homePage
		w.setMode(localWorkspaceMode)
		authenticated := w.modelKey.Value != ""
		w.modelKey.clear()
		if authenticated || w.escape.Base != base || !w.hasCatalog() || !slices.Contains(w.escapeModels, p.Model) {
			w.invalidateCatalog()
			w.escape.Base = base
			w.fetchWorkspaceModels(p.Model)
			return
		}
		w.escape.Model = p.Model
	})
}

func (w *window) escapeModelsAction() { w.fetchWorkspaceModels("") }

func (w *window) fetchWorkspaceModels(requested string) {
	w.useCustomModel()
	p, key := w.escape, w.modelKey.APIKey
	p.Base = strings.TrimSpace(p.Base)
	w.job(&w.homeTask, reading, "正在获取模型目录…", func() (func(), error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		base := p.Base
		if local, err := canonicalEscapeBase(base); err == nil {
			base = local
		}
		ids, err := key.CustomCatalog(ctx, base)
		if err != nil {
			return func() { w.escapeModels, w.escapeCatalogBase, w.escape.Model = nil, "", "" }, err
		}
		if requested != "" {
			if !slices.Contains(ids, requested) {
				return func() { w.escapeModels, w.escapeCatalogBase = ids, base }, errors.New("目录中没有这个模型，请重新选择。")
			}
			p.Model = requested
		} else if !slices.Contains(ids, p.Model) {
			p.Model = ids[0]
		}
		p.Base = base
		return func() { w.escape, w.escapeModels, w.escapeCatalogBase = p, ids, base }, nil
	})
}

func (w *window) refreshLocalWorkspace() {
	p := w.escapeSaved
	w.job(&w.homeTask, reading, "正在检查后台状态…", func() (func(), error) {
		state, err := inspectEscapePrefs(context.Background(), p)
		return func() { w.escapeState = state }, err
	})
}

func (w *window) stopLocalWorkspace() {
	w.generation++
	p := w.escapeSaved
	w.job(&w.homeTask, changing, "正在停止后台…", func() (func(), error) {
		ctx := context.Background()
		stopErr := stopEscapeWorkspace(ctx)
		state, checkErr := inspectEscapePrefs(ctx, p)
		return func() {
			w.escapeState = state
			if stopErr == nil {
				w.closeWorkspaceWindow(localWorkspace)
				w.homeTask.notice = "后台已停止。"
			}
		}, cmp.Or(stopErr, checkErr)
	})
}

func (w *window) canVisitWorkspace() bool {
	return w.escapeState.Running && w.escapeState.Configured && !w.escapeState.Unknown && w.buildBlock() == ""
}

func (w *window) doLocalWorkspace(browser bool) {
	if w.homeTask.busy() || (!browser && w.appOpen()) {
		return
	}
	w.generation++
	if reason := w.buildBlock(); reason != "" {
		w.homeTask.notice = reason
		return
	}
	// Visiting an existing workspace never applies pending model edits or
	// rewrites the saved configuration. Issue a new link on every click.
	if browser && w.canVisitWorkspace() {
		saved := w.escapeSaved
		w.job(&w.homeTask, changing, "正在打开网页端…", func() (func(), error) {
			ctx := context.Background()
			target, err := runningWorkspaceLink(ctx, saved)
			if err != nil {
				state, _ := inspectEscapePrefs(ctx, saved)
				return func() { w.escapeState = state }, err
			}
			return nil, openMacWeb(target)
		})
		return
	}
	if reason := w.customLaunchBlock(); reason != "" {
		w.homeTask.notice = reason
		return
	}
	p, saved, selected := w.escape, w.escapeSaved, w.path
	base, err := canonicalEscapeBase(p.Base)
	if err != nil {
		w.homeTask.notice = err.Error()
		return
	}
	p.Base = base
	progress := "正在准备启动环境…"
	if w.escapeState.Configured && p == w.escapeSaved {
		progress = "正在启动 Claude Science…"
		if browser {
			progress = "正在打开网页端…"
		}
	}
	w.job(&w.homeTask, changing, progress, func() (func(), error) {
		ctx := context.Background()
		if _, err := verifyEscapeOfficialSource(selected); err != nil {
			return nil, errors.New("所选应用已变化，请重新检测本机版本")
		}
		app, layout, err := ensureEscapeCandidate(ctx, p)
		if err != nil {
			state, _ := inspectEscapePrefs(ctx, saved)
			return func() { w.escapeState = state }, err
		}
		if err := saveEscapePrefs(layout, p); err != nil {
			state, _ := inspectEscapePrefs(ctx, saved)
			return func() { w.escapeState = state }, err
		}
		target, state, launchErr := launchEscapeWorkspace(ctx, app, layout, p.Model)
		if launchErr == nil && browser {
			launchErr = openMacWeb(target)
		}
		return func() {
			w.escape, w.escapeSaved, w.escapeState = p, p, state
			if launchErr == nil && !browser {
				w.openWorkspaceWindow(target, localWorkspace)
			}
		}, launchErr
	})
}

func (w *window) useCustomModel() {
	w.workspaceMode, w.homeTask.notice, w.confirm = localWorkspaceMode, "", ""
}

func (w *window) invalidateCatalog() {
	w.useCustomModel()
	w.escapeCatalogBase, w.escapeModels, w.escape.Model = "", nil, ""
}

func (w *window) hasCatalog() bool {
	return w.escapeCatalogBase == w.escape.Base && len(w.escapeModels) > 0
}

func (w *window) customLaunchBlock() string {
	p, state := w.escape, w.escapeState
	switch {
	case strings.TrimSpace(p.Base) == "":
		return "请填写模型服务地址"
	case w.modelKey.Value != "":
		return "API Key 仅用于获取模型，CS 暂不支持带密钥启动"
	}
	if _, err := canonicalEscapeBase(p.Base); err != nil {
		return "此地址仅可获取模型，启动需要本机 HTTP 服务"
	}
	if state.Unknown {
		return "无法确认后台状态，请刷新"
	}
	if state.Running && (!state.Configured || p != w.escapeSaved) {
		return "请先停止后台，再更改启动配置"
	}
	fromCatalog := w.hasCatalog() && slices.Contains(w.escapeModels, p.Model)
	fromSaved := p.Base == w.escapeSaved.Base && p.Model == w.escapeSaved.Model
	if p.Model == "" || (!fromCatalog && !fromSaved) {
		return "请先获取模型，再选择默认模型"
	}
	return ""
}

func (w *window) localConnectionFields(c *ui.Context, sp launchSpacing) {
	t := c.Theme()
	launchGroup(c).Padding(sp.pad, 18).Gap(sp.gap + 2).Children(func() {
		ui.Row(c).FillWidth().MinHeight(23).Gap(10).Children(func() {
			ui.Icon(c, modelIcon).FontSize(t.Rem(1.32)).TextColor(t.Accent)
			ui.Text(c, "模型配置").FontSize(t.Rem(1.15)).FontWeight(600).Role(ui.RoleHeading)
			if w.hasCatalog() {
				ui.Badge(c, fmt.Sprintf("已获取 %d 个模型", len(w.escapeModels))).Background(t.Success.Alpha(.12)).TextColor(t.Success).Role(ui.RoleStatus)
			}
			ui.Spacer(c)
			if w.escapeSaved.Model != "" && (w.escape != w.escapeSaved || w.modelKey.Value != "") {
				ui.Button(c, "取消更改").Padding(2, 9).Disabled(w.homeTask.busy()).OnClick(func() {
					w.modelKey.clear()
					w.invalidateCatalog()
					w.escape = w.escapeSaved
					if w.path != "" {
						w.selectSource()
					}
				})
			} else {
				hint := "启动需本机 HTTP，远程 HTTPS 仅可获取模型"
				ui.Text(c, hint).FontSize(t.Rem(.94)).TextColor(t.TextMuted)
			}
		})
		ui.Form(c, func() {
			ui.Field(c, "服务地址", func() {
				if ui.TextInput(c.Key("workspace-endpoint"), &w.escape.Base).Label("模型服务地址").
					Placeholder("http://127.0.0.1:3425/v1").FillWidth().Disabled(w.homeTask.busy()).Changed() {
					w.modelKey.clear()
					w.invalidateCatalog()
				}
			})
			ui.Field(c, "API Key", func() {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					key := w.modelKey.field(c, "workspace-key", w.homeTask.busy())
					if key.Changed() {
						w.invalidateCatalog()
					}
					if ui.Select(c.Key("workspace-auth"), &w.modelKey.Mode, []string{localmodel.Bearer, localmodel.XAPIKey}).
						Label("认证方式").Tooltip("按服务商要求选择 Bearer 或 x-api-key").MinWidth(0).Width(116).Disabled(w.homeTask.busy()).Changed() {
						w.invalidateCatalog()
					}
				})
			})
			ui.Field(c, "默认模型", func() {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					if w.hasCatalog() {
						picker := ui.Select
						if len(w.escapeModels) > 10 {
							picker = ui.Combobox
						}
						if picker(c.Key("workspace-model"), &w.escape.Model, w.escapeModels).Label("选择模型").Grow(1).MinWidth(0).Disabled(w.homeTask.busy()).Changed() {
							w.useCustomModel()
						}
					} else {
						ui.TextInput(c.Key("workspace-default"), &w.escape.Model).Label("默认模型").Placeholder("获取后选择模型").ReadOnly(true).Grow(1).MinWidth(0)
					}
					iconButton(c.Key("workspace-catalog"), "获取模型", reloadIcon, false).TextColor(t.Accent).Width(116).Disabled(w.homeTask.busy() || strings.TrimSpace(w.escape.Base) == "").OnClick(w.escapeModelsAction)
				})
			})

		}).FillWidth().Gap(sp.gap)
	})
}
