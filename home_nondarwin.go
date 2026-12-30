//go:build !darwin

package main

import (
	"context"
	"runtime"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type macLauncher struct{ workspaceMode int }

func (w *window) observeLauncher(*mygo.Window) {}

func (w *window) launchMenu(menuAction) []*mygo.MenuItem { return nil }

func (w *window) checkHome() { w.refresh() }

func (w *window) modelLaunchAction(c *ui.Context, p modelPrefs) {
	if p.Protocol != chatGPTProtocol || w.subscription == nil {
		return
	}
	toolButton(c, serviceIcon, "用于自定义模式").Disabled(w.homeTask.busy() || w.modelTask.busy() || w.subscription.task.busy()).OnClick(func() {
		w.subscription.selectModel(p.Model, p.Effort)
		if w.subscription.preference() != p || w.checkLatency(p) == 0 {
			w.sourceTab = chatGPTTab
			return
		}
		if len(w.library.items) > 0 && w.library.items[0] != p {
			w.preferSubscription()
		}
		w.workspaceMode = localWorkspaceMode
		w.backHome()
	})
}

func launchWorkspaceOnOpen([]string) bool { return false }
func (w *window) launchRequested()        {}

func (w *window) refreshOnOpen() {
	w.portable = &portableLauncher{start: openPortable, stop: stopPortable, browse: openBrowser}
	w.subscription = &subscriptionSource{scan: func(ctx context.Context) (chatgpt.Catalog, error) { return chatgpt.Discover(ctx, nil) }}
	w.refreshSubscription(true)
	w.refresh()
}

func (w *window) applyPreferred()        {}
func (w *window) syncCatalog(modelPrefs) {}

func (w *window) setMode(mode int) { w.workspaceMode = mode; w.homeTask = activity{} }
func (w *window) onModeSelected() {
	if w.workspaceMode == localWorkspaceMode && (w.portable == nil || w.portable.session == nil) {
		w.checkModelOptions()
	} else {
		w.cancelModelCheck()
	}
}
func (s *updateState) scienceReady() bool {
	return s.Installed.Version == scienceVersion && s.WSLPending == ""
}
func scanAfterInstall(target string) (func(*window), error) {
	if runtime.GOOS == "linux" {
		target = installedPath()
	}
	s, err := localInstallState(target)
	return func(w *window) {
		w.path, w.state, w.ready = target, s, err == nil
		if runtime.GOOS == "windows" {
			w.selectDistro(s, target)
		}
	}, err
}
func (w *window) installExtras(c *ui.Context) {
	if w.state.WSLPending != "" {
		ui.Button(c.Key("cancel"), "取消部署").Disabled(w.homeTask.busy()).OnClick(func() { w.doWSL("cancel", w.path) })
	}
	if w.state.Running {
		w.portableStop(c)
	}
}
func (w *window) openClaudeDesktop() {
	w.job(&w.homeTask, reading, "正在打开 Claude…", func() (func(), error) {
		if apps, err := mygo.Shell.InstalledApps(); err == nil {
			for _, app := range apps {
				if app.Name == "Claude" {
					return nil, mygo.Shell.LaunchApp(app)
				}
			}
		}
		return nil, mygo.Shell.OpenExternal("https://claude.ai/")
	})
}
func (w *window) home(c *ui.Context) {
	w.launchFrame(c, func(sp launchSpacing) {
		if runtime.GOOS == "windows" {
			w.distroPicker(c)
		}
		if w.installView(c) {
			return
		}
		if w.workspaceMode == localWorkspaceMode {
			if w.portable != nil && w.portable.session != nil {
				ui.Text(c, "当前模型 · "+w.portable.choice.Model).SingleLine()
			} else {
				w.modelPickerView(c)
			}
			w.portableControls(c, w.path, w.modelReady() && w.dependenciesReady())
		} else if runtime.GOOS == "windows" {
			w.wslView(c)
		} else {
			w.linuxView(c)
		}
		w.homeTask.feedback(c)
	})
}
func (w *window) dependenciesReady() bool {
	h := w.state.Linux
	return h == nil || h.Desktop && h.SandboxIssue == "" && len(h.Missing) == 0
}
func (w *window) portableStop(c *ui.Context) {
	ui.Button(c.Key("stop"), "停止 CS 后台").Disabled(w.homeTask.busy()).OnClick(func() { w.confirm = "stop-old" })
	w.ask(c, "stop-old", "停止后台？", "正在运行的任务可能中断，请先保存工作。", "确认停止", func() {
		if runtime.GOOS == "windows" {
			w.doWSL("stop", w.path)
		} else {
			w.doLinux("stop")
		}
	})
}
