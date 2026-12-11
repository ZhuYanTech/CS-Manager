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
	homePage  = "Claude Science"
	chatPage  = "自定义模型"
	aboutPage = "管理器更新"
)

type window struct {
	win                                     *mygo.Window
	page, path                              string
	state                                   updateState
	ready, busy                             bool
	confirm, notice                         string
	prefs                                   modelPrefs
	models                                  []string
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
	p := w.prefs
	w.job("正在获取模型目录…", func() (func(), error) {
		catalog := localmodel.Catalog
		if p.Protocol == openAIProtocol {
			catalog = localmodel.OpenAICatalog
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
	p := w.prefs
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
		stream := localmodel.StreamChat
		if p.Protocol == openAIProtocol {
			stream = localmodel.OpenAIStreamChat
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
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(20).Gap(12).Radius(12).Background(t.Surface).Border(1, t.Border).Children(func() { ui.Text(c, title).FontSize(17).Bold(); body() })
}
func (w *window) home(c *ui.Context) {
	s := w.state
	if runtime.GOOS == "windows" {
		w.wslView(c)
		return
	}
	if !officialChannel {
		card(c, "平台支持", func() {
			if w.path != "" {
				ui.Text(c, "检测到可能的 CS 安装："+w.path).FillWidth()
			} else {
				ui.Text(c, "常用目录中未检测到 Claude Science。")
			}
			ui.Text(c, "此平台尚无已核实的 CS 官方安装源。可在「自定义模型」连接本机服务并开始对话。").FillWidth()
			ui.Button(c, "进入自定义模型").OnClick(func() { w.page = chatPage; w.notice = "" })
		})
		return
	}
	card(c, "安装状态", func() {
		installed := s.Installed.Version
		if installed == "" {
			if w.ready {
				installed = "尚未安装"
			} else {
				installed = "待确认"
			}
		} else if s.Installed.Official {
			installed += " · 官方签名"
		} else {
			installed += " · 本地签名"
		}
		ui.Text(c, installed).FontSize(23).Bold()
		ui.Text(c, w.path).FontSize(12).TextColor(c.Theme().TextMuted)
		if s.Latest != "" {
			ui.Text(c, "官方最新版本   "+s.Latest)
		}
		if s.Running {
			ui.Text(c, "CS 正在运行。更新前请正常退出桌面和后台。")
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Button(c.Key("check"), "检查版本").Disabled(w.busy).OnClick(w.refresh)
			ui.PrimaryButton(c.Key("launch"), "启动原版").Disabled(w.busy || !s.Installed.Official).OnClick(func() {
				p := w.path
				w.job("正在打开 Claude Science…", func() (func(), error) { return nil, launchOriginal(p) })
			})
		})
	})
	card(c, "安装与恢复", func() {
		label := "更新到官方版本"
		if s.Installed.Version == "" {
			label = "安装官方原版"
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.PrimaryButton(c.Key("install"), label).Disabled(w.busy || !w.ready || !s.Available || s.Running).OnClick(func() {
				if s.Installed.Version == "" {
					w.apply("install")
				} else {
					w.confirm = "install"
				}
			})
			ui.Button(c.Key("restore"), "恢复上次安装").Disabled(w.busy || s.Running || s.Installed.Version == "").OnClick(func() { w.confirm = "restore" })
		})
		if w.confirm != "" {
			msg := "将保留当前应用备份并安装官方 " + s.Latest + "。官方版使用官方登录和模型。"
			if w.confirm == "restore" {
				msg = "将恢复匹配的应用备份，用户数据库保留当前版本。"
			}
			ui.Text(c, msg).FillWidth()
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c, "取消").OnClick(func() { w.confirm = "" })
				ui.Button(c, "确认").OnClick(func() { w.apply(w.confirm) })
			})
		}
	})
}
func (w *window) chat(c *ui.Context) {
	card(c, "模型连接", func() {
		ui.Select(c.Key("protocol"), &w.prefs.Protocol, []string{anthropicProtocol, openAIProtocol}).Label("接口协议").FillWidth().Disabled(w.busy)
		ui.TextInput(c.Key("endpoint"), &w.prefs.Base).Label("本地 API 地址").Placeholder("http://127.0.0.1:3425").FillWidth().Disabled(w.busy)
		ui.Row(c).Gap(8).Children(func() {
			if w.catalogBase == w.prefs.Base && w.catalogProtocol == w.prefs.Protocol && len(w.models) > 0 {
				ui.Select(c.Key("model-list"), &w.prefs.Model, w.models).Grow(1).Disabled(w.busy)
			} else {
				ui.TextInput(c.Key("model-id"), &w.prefs.Model).Placeholder("模型 ID").Label("模型 ID").Grow(1).Disabled(w.busy)
			}
			ui.Button(c, "获取模型目录").Disabled(w.busy).OnClick(w.modelsAction)
		})
		if w.catalogBase == w.prefs.Base && w.catalogProtocol == w.prefs.Protocol && len(w.models) > 0 {
			ui.Text(c, fmt.Sprintf("目录已连接 · %d 个模型", len(w.models))).FontSize(12)
		}
		if w.verified.Model != "" && w.verified == w.prefs {
			ui.Text(c, "模型回复已验证 · "+w.prefs.Model).FontSize(12)
		}
	})
	card(c, "本地对话", func() {
		if len(w.messages) == 0 {
			ui.Text(c, "对话在 CS Manager 中进行，消息发送到上方的本机服务。").FillWidth().TextColor(c.Theme().TextMuted)
		} else {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, w.chatModel).Grow(1)
				ui.Button(c, "新对话").Disabled(w.busy).OnClick(func() { w.messages = nil; w.draft = "" })
			})
			for _, m := range w.messages {
				speaker := "你"
				if m.Role == "assistant" {
					speaker = w.chatModel
				}
				ui.Text(c, speaker).FontSize(12).Bold()
				ui.Text(c, m.Content).FillWidth()
			}
		}
		if w.cancelReply != nil {
			if w.partial != "" {
				ui.Text(c, w.partial).FillWidth()
			}
			ui.Button(c, "停止生成").OnClick(w.cancelReply)
		}
		ui.TextArea(c.Key("draft"), &w.draft).Label("消息").Placeholder("输入消息…").FillWidth().Height(80).Disabled(w.busy)
		ui.PrimaryButton(c, "发送").Disabled(w.busy || w.prefs.Model == "" || strings.TrimSpace(w.draft) == "").OnClick(w.send)
	})
}
func (w *window) about(c *ui.Context) {
	card(c, "CS Manager", func() {
		ui.Text(c, "当前版本   "+strings.TrimSpace(buildVersion))
		ui.Text(c, "更新通道   npm · "+npmPackage).TextColor(c.Theme().TextMuted)
		if w.npmLatest != "" {
			ui.Text(c, "npm 最新版本   "+w.npmLatest)
		}
		ui.Button(c, "检查管理器更新").Disabled(w.busy).OnClick(func() {
			w.job("正在查询 npm…", func() (func(), error) { v, e := npmVersion(context.Background()); return func() { w.npmLatest = v }, e })
		})
		cmp, _ := compareVersions(w.npmLatest, strings.TrimSpace(buildVersion))
		if cmp > 0 {
			ui.Text(c, "更新将安装到 npm 全局目录，下次通过 cs-manager 启动新版。").FillWidth()
			ui.PrimaryButton(c, "通过 npm 更新").Disabled(w.busy).OnClick(func() {
				v := w.npmLatest
				w.job("正在更新 npm 包…", func() (func(), error) {
					e := upgradeManager(context.Background(), v)
					return func() { w.notice = "已安装 " + v + "，请通过 cs-manager 启动。" }, e
				})
			})
		}
	})
}
func (w *window) view(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Width(166).FillHeight().Padding(14, 18).Gap(12).Background(t.Surface).Children(func() {
			ui.Text(c, "CS Manager").FontSize(21).Bold()
			ui.Divider(c)
			for _, page := range []string{homePage, chatPage, aboutPage} {
				button := ui.Button
				if page == w.page {
					button = ui.PrimaryButton
				}
				item := button(c.Key(page), page)
				item.FillWidth().Disabled(w.busy).OnClick(func() { w.page = page; w.notice = ""; w.confirm = "" })
			}
		})
		ui.Scroll(c.Key("content-" + w.page)).Grow(1).FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(22).Gap(16).Children(func() {
				ui.Text(c, w.page).FontSize(26).Bold().Role(ui.RoleHeading)
				if w.notice != "" {
					ui.Text(c, w.notice).FillWidth().Role(ui.RoleStatus)
				}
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
}
func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-psn_") {
		if err := cli(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	mygo.App.SetName("CS Manager")
	w := &window{page: homePage, path: installedPath(), prefs: loadPrefs()}
	mygo.App.WhenReady(func() {
		w.win = mygo.NewWindow(mygo.WindowOptions{Title: "CS Manager", Width: 850, Height: 640, MinWidth: 690, MinHeight: 480, Content: ui.View(w.view)})
		w.win.OnClose(func(e *mygo.CloseEvent) {
			if w.busy {
				e.PreventDefault()
			}
		})
		w.refresh()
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
