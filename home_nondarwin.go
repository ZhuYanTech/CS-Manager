//go:build !darwin

package main

import (
	"context"
	"runtime"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type macLauncher struct{}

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
		w.page = homePage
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

func (w *window) platformView(c *ui.Context) { w.sidebarView(c) }

func (w *window) home(c *ui.Context) {
	if runtime.GOOS == "windows" {
		w.wslView(c)
	} else {
		w.linuxView(c)
	}
}

func (w *window) applyPreferred()        {}
func (w *window) syncCatalog(modelPrefs) {}
