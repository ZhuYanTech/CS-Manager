package desktop

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

// A Linux session runs directly or in a selected WSL2 distro. The desktop
// host owns both the source catalog and the inference handler in either case.
type portableSession interface {
	URL(context.Context) (string, error)
	Stop(context.Context) error
	Close()
}

type portableLauncher struct {
	start   func(ctx context.Context, target, model, provider string, models http.Handler) (portableSession, error)
	stop    func(context.Context, string) error
	browse  func(string) error
	session portableSession
	target  string
	choice  modelPrefs
}

func (l *portableLauncher) close() {
	if l.session != nil {
		l.session.Close()
	}
	l.session, l.target, l.choice = nil, "", modelPrefs{}
}

// Use the saved preference, never an unsaved selection on the settings page.
func (w *window) portableRoute() (modelRoute, bool) {
	if len(w.library.items) == 0 || w.library.loadErr != nil || w.subscription == nil {
		return modelRoute{}, false
	}
	p := w.library.items[0]
	if p.Protocol != chatGPTProtocol || !localmodel.ValidWorkspaceID(p.Model) || w.checkLatency(p) == 0 {
		return modelRoute{}, false
	}
	for _, m := range w.subscription.catalog.Models {
		if m.ID == p.Model && (p.Effort == "" || slices.Contains(m.Efforts, p.Effort)) {
			return w.withSubscriptionCatalog(modelRoute{choice: p}), true
		}
	}
	return modelRoute{}, false
}

func (w *window) portableControls(c *ui.Context, target string, ready bool) {
	l := w.portable
	if l == nil || w.subscription == nil || !ready && l.session == nil && l.target == "" {
		return
	}
	_, ok := w.portableRoute()
	running := l.session != nil
	busy := w.homeTask.busy() || w.modelTask.busy() || w.confirm != ""
	label := "启动自定义模式"
	if running {
		label = "重新打开"
		detail := "当前模型 · " + l.choice.Model + " · ChatGPT 订阅"
		if target != l.target {
			detail += " · " + l.target
		}
		ui.Row(c).Gap(7).MaxWidth(510).Children(func() {
			ui.Icon(c, modelIcon).Size(16, 16).TextColor(c.Theme().Accent)
			ui.Text(c, detail).MinWidth(0).SingleLine().Tooltip(detail)
		})
	}
	ui.Row(c).Gap(10).Children(func() {
		if running || ok && ready {
			footerButton(c.Key("custom-open"), label, browserIcon, true).Disabled(busy).OnClick(func() { w.launchPortable(target) })
		} else if ready {
			footerButton(c.Key("custom-setup"), "配置 ChatGPT", settingsIcon, true).Disabled(busy).OnClick(func() { w.page, w.sourceTab = modelsPage, chatGPTTab })
		}
		if running || l.target != "" && target == l.target {
			footerButton(c.Key("custom-stop"), "停止自定义后台", stopIcon, false).Disabled(busy).OnClick(func() { w.confirm = "custom-stop" })
		}
	})
	w.ask(c, "custom-stop", "停止自定义后台？", "将保留项目和对话记录。仍有任务运行时不会停止。", "确认停止", w.stopPortableProject)
}

func (w *window) launchPortable(target string) {
	l := w.portable
	r, ok := w.portableRoute()
	s := l.session
	opening := s == nil
	if opening && (!ok || target == "") {
		return
	}
	if s != nil {
		target = l.target
	}
	w.job(&w.homeTask, changing, "正在打开自定义模式…", func() (func(), error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		var err error
		if s == nil {
			handler := r.handler(chatGPTProtocol, completeSubscription)
			s, err = l.start(ctx, target, r.choice.Model, providerID(r.choice, chatGPTProtocol), handler)
			if err != nil {
				// A previous Manager may have left an idle daemon with a different
				// configuration. Keep Stop available without requiring a new login.
				return func() { l.target = target }, err
			}
		}
		link, err := s.URL(ctx)
		if err == nil {
			if !linuxworkspace.ValidLink(link) {
				err = errors.New("自定义模式返回的本机链接无效。")
			} else if l.browse(link) != nil {
				err = errors.New("无法打开默认浏览器，请检查浏览器设置后重新打开。")
			}
		}
		return func() {
			if opening {
				l.target, l.choice, l.session = target, r.choice, s
				if remote, ok := s.(interface{ Done() <-chan struct{} }); ok {
					go func() {
						<-remote.Done()
						w.post(func() {
							if l.session == s {
								l.close()
								l.target = target
								w.toast = "WSL2 连接已断开，请重新启动自定义模式。"
							}
						})
					}()
				}
			}
		}, err
	})
}

func (w *window) stopPortableProject() {
	l := w.portable
	s, target := l.session, l.target
	if target == "" {
		return
	}
	w.job(&w.homeTask, changing, "正在检查任务并停止自定义后台…", func() (func(), error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var err error
		if s != nil {
			err = s.Stop(ctx)
		} else {
			err = l.stop(ctx, target)
		}
		if err != nil {
			return nil, err
		}
		return func() { l.close(); w.toast = "自定义后台已停止" }, nil
	})
}
