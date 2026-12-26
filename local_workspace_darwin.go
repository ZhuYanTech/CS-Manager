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

func appDialogOptions(parent *mygo.Window) mygo.OpenDialogOptions {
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

func (w *window) pickOfficialApp() {
	w.job(&w.homeTask, changing, "请选择官方 Claude Science 应用…", func() (func(), error) {
		path, err := appPickerPath(mygo.Dialog.Open(appDialogOptions(w.win)))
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
	base, err := workspaceOrigin(p.Base)
	if err != nil {
		return
	}
	toolButton(c, desktopIcon, "用于自定义启动").Disabled(w.homeTask.busy() || w.modelTask.busy()).OnClick(func() {
		w.page = homePage
		w.setMode(localWorkspaceMode)
		authenticated := w.modelKey.Value != ""
		w.modelKey.clear()
		if authenticated || w.draft.Base != base || !w.hasCatalog() || !slices.Contains(w.catalogModels, p.Model) {
			w.invalidateCatalog()
			w.draft.Base = base
			w.fetchWorkspaceModels(p.Model)
			return
		}
		w.draft.Model = p.Model
	})
}

func (w *window) refreshCatalog() { w.fetchWorkspaceModels("") }

func (w *window) fetchWorkspaceModels(requested string) {
	w.useCustomModel()
	p, key := w.draft, w.modelKey.APIKey
	p.Base = strings.TrimSpace(p.Base)
	w.job(&w.homeTask, reading, "正在获取模型目录…", func() (func(), error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		base := p.Base
		if local, err := workspaceOrigin(base); err == nil {
			base = local
		}
		ids, err := key.CustomCatalog(ctx, base)
		if err != nil {
			return func() { w.catalogModels, w.catalogBase, w.draft.Model = nil, "", "" }, err
		}
		if requested != "" {
			if !slices.Contains(ids, requested) {
				return func() { w.catalogModels, w.catalogBase = ids, base }, errors.New("目录中没有这个模型，请重新选择。")
			}
			p.Model = requested
		} else if !slices.Contains(ids, p.Model) {
			p.Model = ids[0]
		}
		p.Base = base
		return func() { w.draft, w.catalogModels, w.catalogBase = p, ids, base }, nil
	})
}

func (w *window) refreshLocalWorkspace() {
	p := w.saved
	w.job(&w.homeTask, reading, "正在检查后台状态…", func() (func(), error) {
		state, err := inspectWorkspace(context.Background(), p)
		return func() { w.workspace = state }, err
	})
}

func (w *window) stopLocalWorkspace() {
	w.generation++
	p := w.saved
	w.job(&w.homeTask, changing, "正在停止后台…", func() (func(), error) {
		ctx := context.Background()
		stopErr := stopWorkspace(ctx)
		state, checkErr := inspectWorkspace(ctx, p)
		return func() {
			w.workspace = state
			if stopErr == nil {
				w.closeWorkspaceWindow(localWorkspace)
				w.homeTask.notice = "后台已停止。"
			}
		}, cmp.Or(stopErr, checkErr)
	})
}

func (w *window) canVisitWorkspace() bool {
	return w.workspace.Running && w.workspace.Configured && !w.workspace.Unknown && w.buildBlock() == ""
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
	visit := w.canVisitWorkspace()
	if reason := w.customLaunchBlock(); reason != "" && !(browser && visit) {
		w.homeTask.notice = reason
		return
	}
	opening := "打开工作区窗口"
	if browser {
		opening = "打开系统默认浏览器"
	}
	// Both entries can reuse a verified live daemon. Pending edits never
	// replace the saved settings or affect a browser visit.
	if visit {
		saved := w.saved
		w.launchJob(browser, 2, "连接已运行的工作区", func(report launchReport) (func(), error) {
			ctx := context.Background()
			target, err := runningWorkspaceLink(ctx, saved)
			if err != nil {
				state, _ := inspectWorkspace(ctx, saved)
				return func() { w.workspace = state }, err
			}
			report(2, opening)
			if browser {
				return nil, openMacWeb(target)
			}
			return func() { w.openWorkspaceWindow(target, localWorkspace) }, nil
		})
		return
	}
	p, saved, selected := w.draft, w.saved, w.path
	base, err := workspaceOrigin(p.Base)
	if err != nil {
		w.homeTask.notice = err.Error()
		return
	}
	p.Base = base
	w.launchJob(browser, 3, "校验应用和工作区", func(report launchReport) (func(), error) {
		ctx := context.Background()
		app, layout, err := prepareWorkspace(ctx, selected, p, func(detail string) { report(1, detail) })
		if err != nil {
			state, _ := inspectWorkspace(ctx, saved)
			return func() { w.workspace = state }, err
		}
		if err := saveWorkspacePrefs(layout, p); err != nil {
			state, _ := inspectWorkspace(ctx, saved)
			return func() { w.workspace = state }, err
		}
		report(2, "等待本机服务就绪")
		target, state, launchErr := launchWorkspace(ctx, app, layout, p.Model)
		if launchErr == nil {
			report(3, opening)
			if browser {
				launchErr = openMacWeb(target)
			}
		}
		return func() {
			w.draft, w.saved, w.workspace = p, p, state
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
	w.catalogBase, w.catalogModels, w.draft.Model = "", nil, ""
}

func (w *window) hasCatalog() bool {
	return w.catalogBase == w.draft.Base && len(w.catalogModels) > 0
}

func (w *window) customLaunchBlock() string {
	p, state := w.draft, w.workspace
	switch {
	case strings.TrimSpace(p.Base) == "":
		return "请填写模型服务地址"
	case w.modelKey.Value != "":
		return "API Key 仅用于获取模型，CS 暂不支持带密钥启动"
	}
	if _, err := workspaceOrigin(p.Base); err != nil {
		return "此地址仅可获取模型，启动需要本机 HTTP 服务"
	}
	if state.Unknown {
		return "无法确认后台状态，请刷新"
	}
	if state.Running && (!state.Configured || p != w.saved) {
		return "请先停止后台，再更改启动配置"
	}
	fromCatalog := w.hasCatalog() && slices.Contains(w.catalogModels, p.Model)
	fromSaved := p.Base == w.saved.Base && p.Model == w.saved.Model
	if p.Model == "" || (!fromCatalog && !fromSaved) {
		return "请先获取模型，再选择默认模型"
	}
	return ""
}

func (w *window) localConnectionFields(c *ui.Context, sp launchSpacing) {
	t := c.Theme()
	launchGroup(c.Key("local-connection")).Padding(sp.pad, 18).Gap(sp.gap + 2).Transition(launcherPanelMotion).Children(func() {
		ui.Row(c).FillWidth().MinHeight(23).Gap(10).Children(func() {
			ui.Icon(c, modelIcon).FontSize(t.Rem(1.32)).TextColor(t.Accent)
			ui.Text(c, "模型配置").FontSize(t.Rem(1.15)).FontWeight(600).Role(ui.RoleHeading)
			w.launchStatus(c)
			if w.hasCatalog() {
				ui.Badge(c, fmt.Sprintf("已获取 %d 个模型", len(w.catalogModels))).Background(t.Success.Alpha(.12)).TextColor(t.Success).Role(ui.RoleStatus)
			}
			ui.Spacer(c)
			if w.saved.Model != "" && (w.draft != w.saved || w.modelKey.Value != "") {
				ui.Button(c, "取消更改").Padding(2, 9).Disabled(w.homeTask.busy()).OnClick(func() {
					w.modelKey.clear()
					w.invalidateCatalog()
					w.draft = w.saved
					if w.path != "" {
						w.selectSource()
					}
				})
			} else {
				hint := "可查询目录；此版本不支持外部模型推理"
				ui.Text(c, hint).FontSize(t.Rem(.94)).TextColor(t.TextMuted)
			}
		})
		ui.Form(c, func() {
			ui.Field(c, "服务地址", func() {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					endpoint := ui.TextInput(c.Key("workspace-endpoint"), &w.draft.Base).Label("模型服务地址").
						Placeholder("http://127.0.0.1:3425/v1").Grow(1).MinWidth(0).Disabled(w.homeTask.busy())
					if endpoint.Changed() {
						w.modelKey.clear()
						w.invalidateCatalog()
					}
					canFetch := !w.homeTask.busy() && strings.TrimSpace(w.draft.Base) != ""
					fetch := iconButton(c.Key("workspace-catalog"), "获取模型", reloadIcon, false).TextColor(t.Accent).Width(116).Disabled(!canFetch)
					if canFetch && (endpoint.Submitted() || fetch.Clicked()) {
						w.refreshCatalog()
					}
				})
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
						if len(w.catalogModels) > 10 {
							picker = ui.Combobox
						}
						if picker(c.Key("workspace-model"), &w.draft.Model, w.catalogModels).Label("选择模型").Grow(1).MinWidth(0).Disabled(w.homeTask.busy()).Changed() {
							w.useCustomModel()
						}
					} else {
						ui.TextInput(c.Key("workspace-default"), &w.draft.Model).Label("默认模型").Placeholder("获取后选择模型").ReadOnly(true).Grow(1).MinWidth(0)
					}
				})
			})

		}).FillWidth().Gap(sp.gap)
	})
}
