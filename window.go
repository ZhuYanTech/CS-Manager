package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	homePage  = "启动"
	chatPage  = "本机连接诊断"
	aboutPage = "设置"
)

type window struct {
	macLauncher
	win                                     *mygo.Window
	workspaces                              map[string]*mygo.Window
	page, path                              string
	state                                   updateState
	ready, busy                             bool
	confirm, notice                         string
	prefs                                   modelPrefs
	models                                  []string
	escapeModels                            []string
	escapeCatalogBase                       string
	escape, escapeSaved                     escapePrefs
	escapeState                             workspaceState
	workspaceMode                           int
	modelKey, diagnosticKey                 sessionKey
	catalogBase, chatBase, chatModel, draft string
	messages                                []localmodel.Message
	npmLatest                               string
	catalogProtocol                         string
	chatProtocol                            string
	verified                                modelPrefs
	partial                                 string
	cancelReply                             context.CancelFunc
	resumeChecked                           bool
}

// Worker returns a closure applied only on the UI thread. Capture editable input before starting.
func (w *window) job(label string, work func() (func(), error)) {
	if w.busy {
		return
	}
	w.busy = true
	w.notice = label
	w.confirm = ""
	go func() {
		done, err := work()
		w.win.Update(func() {
			w.busy = false
			w.notice = ""
			if done != nil {
				done()
			}
			if err != nil {
				w.notice = err.Error()
			}
		})
	}()
}
func (w *window) refresh() {
	old := w.path
	w.job("正在检查本机安装和版本…", func() (func(), error) {
		p := installedPath()
		s, err := checkOfficial(context.Background(), p)
		return func() {
			w.path = p
			w.state = s
			w.ready = err == nil
			if runtime.GOOS == "windows" {
				w.selectDistro(s, old)
				if !w.resumeChecked && err == nil {
					w.resumeChecked = true
					if shouldResume(s) {
						w.doWSL("setup", s.WSLPending)
					}
				}
			}
		}, err
	})
}
func (w *window) apply(action string) {
	p, v := w.path, w.state.Latest
	w.job("正在校验应用包，请保留此窗口…", func() (func(), error) {
		var err error
		msg := ""
		switch action {
		case "install":
			_, err = installOfficial(context.Background(), p, v)
			msg = "已安装官方版本 " + v
		case "restore":
			var version string
			version, err = restoreOfficial(p)
			msg = "已恢复 " + version
		}
		s, checkErr := checkOfficial(context.Background(), p)
		return func() {
			w.state = s
			w.ready = checkErr == nil
			if err == nil {
				w.notice = msg
				if checkErr != nil {
					w.notice += "。刷新版本失败：" + checkErr.Error()
				}
			}
		}, err
	})
}
func (w *window) modelsAction() {
	p, key := w.prefs, w.diagnosticCredentials()
	w.job("正在获取模型目录…", func() (func(), error) {
		catalog := key.Catalog
		if p.Protocol == openAIProtocol {
			catalog = key.OpenAICatalog
		}
		ids, err := catalog(context.Background(), p.Base)
		if err != nil {
			return func() { w.catalogBase = ""; w.models = nil }, err
		}
		if !slices.Contains(ids, p.Model) {
			p.Model = ids[0]
		}
		e := savePrefs(p)
		return func() { w.models = ids; w.catalogBase = p.Base; w.catalogProtocol = p.Protocol; w.prefs = p }, e
	})
}
func (w *window) send() {
	p, key := w.prefs, w.diagnosticCredentials()
	text := strings.TrimSpace(w.draft)
	if text == "" {
		return
	}
	history := slices.Clone(w.messages)
	if p.Base != w.chatBase || p.Model != w.chatModel || p.Protocol != w.chatProtocol {
		history = nil
	}
	history = append(history, localmodel.Message{Role: "user", Content: text})
	if w.busy {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	w.cancelReply = cancel
	w.partial = ""
	w.verified = modelPrefs{}
	w.job("等待模型回复…", func() (func(), error) {
		defer cancel()
		stream := key.StreamChat
		if p.Protocol == openAIProtocol {
			stream = key.OpenAIStreamChat
		}
		var partial strings.Builder
		var last time.Time
		reply, err := stream(ctx, p.Base, p.Model, history, func(piece string) {
			partial.WriteString(piece)
			if time.Since(last) < 50*time.Millisecond {
				return
			}
			last = time.Now()
			snapshot := partial.String()
			w.win.Update(func() { w.partial = snapshot; w.notice = "正在接收回复…" })
		})
		if err != nil {
			return func() { w.cancelReply = nil; w.partial = "" }, err
		}
		saveErr := savePrefs(p)
		return func() {
			w.messages = append(history, localmodel.Message{Role: "assistant", Content: reply})
			w.chatBase = p.Base
			w.chatModel = p.Model
			w.verified = p
			w.chatProtocol = p.Protocol
			w.cancelReply = nil
			w.partial = ""
			w.draft = ""
		}, saveErr
	})
}
func card(c *ui.Context, title string, body func()) {
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Divider(c)
		sectionTitle(c, title)
		body()
	})
}
func (w *window) chat(c *ui.Context) {
	catalogReady := w.catalogBase == w.prefs.Base && w.catalogProtocol == w.prefs.Protocol && len(w.models) > 0
	ui.Form(c, func() {
		ui.Field(c, "服务地址", func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				if ui.TextInput(c.Key("endpoint"), &w.prefs.Base).Label("本地 API 地址").
					Placeholder("http://127.0.0.1:3425").Grow(1).MinWidth(0).Disabled(w.busy).Changed() {
					w.diagnosticKey.clear()
					w.resetDiagnostics()
				}
				if ui.Select(c.Key("protocol"), &w.prefs.Protocol, []string{anthropicProtocol, openAIProtocol}).
					Label("接口协议").Width(216).Disabled(w.busy).Changed() {
					w.diagnosticKey.clear()
					w.resetDiagnostics()
				}
			})
		})
		ui.Field(c, "API Key", func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				if w.diagnosticKey.field(c, "diagnostic-key", w.busy).Changed() {
					w.resetDiagnostics()
				}
				ui.Text(c, w.diagnosticCredentials().Mode).TextColor(c.Theme().TextMuted).Width(112)
			})
		})
		ui.Field(c, "测试模型", func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				if catalogReady {
					ui.Select(c.Key("model-list"), &w.prefs.Model, w.models).Label("模型").Grow(1).MinWidth(0).Disabled(w.busy)
				} else {
					ui.TextInput(c.Key("model-id"), &w.prefs.Model).Placeholder("输入模型 ID 或获取目录").Label("模型 ID").Grow(1).MinWidth(0).Disabled(w.busy)
				}
				ui.Button(c, "获取模型目录").Width(112).Disabled(w.busy || strings.TrimSpace(w.prefs.Base) == "").OnClick(w.modelsAction)
			})
		})
	}).FillWidth()
	if w.verified.Model != "" && w.verified == w.prefs {
		supportingText(c, "模型回复已验证 · "+w.prefs.Model)
	} else if catalogReady {
		supportingText(c, fmt.Sprintf("目录已连接 · %d 个模型", len(w.models)))
	}
	card(c, "本地对话", func() {
		if len(w.messages) == 0 {
			supportingText(c, "仅用于手动测试本机服务。获取目录不会发送消息。")
		}
		if len(w.messages) > 0 {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, w.chatModel).Grow(1).MinWidth(0).SingleLine().TextColor(c.Theme().TextMuted)
				ui.Button(c, "新对话").Disabled(w.busy).OnClick(func() { w.messages = nil; w.draft = "" })
			})
			for _, m := range w.messages {
				speaker := "你"
				if m.Role == "assistant" {
					speaker = w.chatModel
				}
				w.chatMessage(c, speaker, m.Content, m.Role == "user")
			}
		}
		if w.partial != "" {
			w.chatMessage(c, w.prefs.Model, w.partial, false)
		}
		ui.TextArea(c.Key("draft"), &w.draft).Label("消息").Placeholder("输入测试消息…").FillWidth().Height(84).Disabled(w.busy)
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			if w.cancelReply != nil {
				ui.Button(c, "停止生成").OnClick(w.cancelReply)
				return
			}
			ui.PrimaryButton(c, "发送").Disabled(w.busy || strings.TrimSpace(w.prefs.Base) == "" || w.prefs.Model == "" || strings.TrimSpace(w.draft) == "").OnClick(w.send)
		})
	})
}
func (w *window) chatMessage(c *ui.Context, speaker, text string, user bool) {
	t := c.Theme()
	message := ui.Column(c).FillWidth().Gap(5)
	if user {
		message.MaxWidthPercent(90).AlignSelf(ui.End).Padding(10, 14).Radius(t.Radius).Background(t.Surface)
	}
	message.Children(func() {
		ui.Text(c, speaker).FillWidth().FontWeight(600).TextColor(t.TextMuted)
		ui.Text(c, text).FillWidth()
	})
}

func (w *window) managerUpdateActions(c *ui.Context) {
	ui.Button(c, "检查管理器更新").Disabled(w.busy).OnClick(func() {
		w.job("正在查询 npm…", func() (func(), error) { v, e := npmVersion(context.Background()); return func() { w.npmLatest = v }, e })
	})
	cmp, _ := compareVersions(w.npmLatest, strings.TrimSpace(buildVersion))
	if cmp > 0 {
		ui.Button(c, "通过 npm 更新").Tooltip("安装到 npm 全局目录，下次通过 cs-manager 启动新版").Disabled(w.busy).OnClick(func() {
			v := w.npmLatest
			w.job("正在更新 npm 包…", func() (func(), error) {
				e := upgradeManager(context.Background(), v)
				return func() { w.notice = "已安装 " + v + "，请通过 cs-manager 启动。" }, e
			})
		})
	}
}

func (w *window) about(c *ui.Context) {
	ui.Button(c, chatPage).AlignSelf(ui.Start).Disabled(w.busy).OnClick(func() { w.page, w.notice = chatPage, "" })
	card(c, "CS Manager", func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			ui.Text(c, "当前版本").TextColor(c.Theme().TextMuted)
			ui.Badge(c, strings.TrimSpace(buildVersion))
		})
		supportingText(c, "npm 更新通道 · "+npmPackage)
		if w.npmLatest != "" {
			ui.Text(c, "npm 最新版本  "+w.npmLatest)
		}
		w.managerUpdateActions(c)
	})
}
func (w *window) view(c *ui.Context) {
	t := managerTheme(c)
	c.SetTheme(t)
	w.platformView(c)
}

func (w *window) sidebarView(c *ui.Context) {
	inset := float32(38)
	if width, _ := c.Size(); width < 780 {
		inset = 24
	}
	ui.Row(c).Fill().Children(func() {
		w.navigation(c)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			ui.Row(c).FillWidth().Height(48).Shrink(0).AlignItems(ui.Center).Padding(0, inset).Children(func() {
				ui.Text(c, w.page).FontWeight(600).Role(ui.RoleHeading)
			})
			ui.Divider(c)
			ui.Scroll(c.Key("content-" + w.page)).Grow(1).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(760).Padding(22, inset, 32).Gap(16).Children(func() {
					w.jobStatus(c)
					switch w.page {
					case homePage:
						w.home(c)
					case chatPage:
						w.chat(c)
					case aboutPage:
						w.about(c)
					}
				})
			})
		})
	})
}
func newManagerWindow(w *window) *mygo.Window {
	opts := mygo.WindowOptions{Title: "CS Manager", Width: 850, Height: 640, MinWidth: 690, MinHeight: 480, Content: ui.View(w.view)}
	if runtime.GOOS == "darwin" {
		opts.Width, opts.Height = 780, 590
	}
	win := mygo.NewWindow(opts)
	w.observeLauncher(win)
	win.OnClose(func(e *mygo.CloseEvent) {
		if w.busy {
			e.PreventDefault()
		}
	})
	return win
}

var managerInitialPath = installedPath

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-psn_") && !launchWorkspaceOnOpen(os.Args[1:]) {
		if err := cli(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	mygo.App.SetName("CS Manager")
	w := &window{page: homePage, path: managerInitialPath(), prefs: loadPrefs()}
	mygo.App.WhenReady(func() {
		w.modelKey.Mode = localmodel.Bearer
		w.win = newManagerWindow(w)
		w.refreshOnOpen()
	})
	mygo.App.OnActivate(func(bool) {
		if w.win != nil && w.win.IsDestroyed() {
			w.win = newManagerWindow(w)
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if w.busy {
			e.PreventDefault()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
