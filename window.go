package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	homePage     = "Claude Science"
	modelsPage   = "模型配置"
	localPage    = "本机服务"
	versionsPage = "安装管理"
	aboutPage    = "管理器更新"
)

type window struct {
	macLauncher
	win                              *mygo.Window
	post                             func(func())
	page, confirm, toast             string
	homeTask, modelTask, managerTask activity
	refreshMenu                      func()
	publishingDownloads              int

	path                               string
	state                              updateState
	ready, resumeChecked               bool
	npmLatest, npmInstalled, npmStatus string
	npmAvailable                       bool

	sourceTab    int
	gateway      gatewaySource
	checked      map[modelPrefs]time.Duration
	sessionKeys  map[modelPrefs]localmodel.APIKey
	subscription *subscriptionSource
	portable     *portableLauncher
	library      modelLibrary
	modelList    ui.ListState
}

type operation int

const (
	idle operation = iota
	reading
	changing
)

type activity struct {
	operation operation
	notice    string
	failed    bool
}

func (a *activity) busy() bool { return a.operation != idle }

// Each page owns its result and serializes its own jobs. Workers capture inputs
// before leaving the UI thread and only publish state through post.
func (w *window) job(a *activity, op operation, label string, work func() (func(), error)) {
	if a.busy() {
		return
	}
	*a = activity{operation: op, notice: label}
	go func() {
		done, err := work()
		w.post(func() {
			*a = activity{}
			if done != nil {
				done()
			}
			if err != nil {
				a.notice = err.Error()
				a.failed = true
			}
			if w.refreshMenu != nil && (a == &w.homeTask || a == &w.modelTask && op == changing) {
				w.refreshMenu()
			}
		})
	}()
}

func (a *activity) feedback(c *ui.Context) {
	if a.notice == "" {
		return
	}
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		if a.busy() {
			ui.Spinner(c).Label("正在处理")
		}
		text := ui.Text(c, a.notice).Grow(1).LineHeight(1.45).Selectable().Role(ui.RoleStatus)
		if a.failed {
			text.TextColor(c.Theme().Danger.Mix(c.Theme().Text, .2)).Role(ui.RoleAlert)
		}
	})
}

func (w *window) blocksClose() bool {
	return w.publishingDownloads > 0 || w.homeTask.operation == changing ||
		w.managerTask.operation == changing || w.modelTask.operation == changing
}

// The last button is the default when pressing Enter. Escape always cancels.
func (w *window) ask(c *ui.Context, id, title, message, action string, accept func()) {
	if w.confirm != id {
		return
	}
	open := true
	choice := ui.AlertDialog(c.Key(id), &open, title, message, action, "取消")
	if !open {
		w.confirm = ""
		if choice == 0 {
			accept()
		}
	}
}

func navIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path fill="none" stroke="black" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" d="` + path + `"/></svg>`))
}

var (
	backIcon    = navIcon("M20 12H4m7-7-7 7 7 7")
	serviceIcon = navIcon("M3 5h18v10H3z M12 15v5m-5 0h10")
	scienceIcon = navIcon("M19 5a10 10 0 1 0 0 14 M6 12h4l2-5 3 10 2-5h5")
	modelsIcon  = navIcon("M12 2 2 7l10 5 10-5z M2 12l10 5 10-5 M2 17l10 5 10-5")
	updateIcon  = navIcon("M12 3v12 M7 10l5 5 5-5 M3 15v3a3 3 0 0 0 3 3h12a3 3 0 0 0 3-3v-3")
	starIcon    = navIcon("M12 2l3.1 6.4 7 1-5.1 5 1.2 7-6.2-3.3-6.2 3.3 1.2-7-5.1-5 7-1z")
	copyIcon    = navIcon("M10 8h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2z M15 5V4a1 1 0 0 0-1-1H5a2 2 0 0 0-2 2v9a1 1 0 0 0 1 1h1")
	editIcon    = navIcon("M4 16 17 3a2 2 0 0 1 3 0l1 1a2 2 0 0 1 0 3L8 20l-5 1z M14 6l4 4")
)

func (w *window) navigation(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(180).FillHeight().Shrink(0).Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "CS Manager").FontSize(18).Bold().Padding(24, 18, 12, 18)
		if ui.Sidebar(c, &w.page, func() {
			if runtime.GOOS == "darwin" {
				ui.SidebarItem(c, homePage, backIcon, "返回首页").Padding(9, 8)
			} else {
				ui.SidebarItem(c, homePage, scienceIcon, homePage).Padding(9, 8)
			}
			ui.SidebarItem(c, modelsPage, modelsIcon, modelsPage).Padding(9, 8)
			if runtime.GOOS == "darwin" {
				ui.SidebarItem(c, localPage, serviceIcon, localPage).Padding(9, 8)
				ui.SidebarItem(c, versionsPage, scienceIcon, versionsPage).Padding(9, 8)
			}
			ui.SidebarItem(c, aboutPage, updateIcon, aboutPage).Padding(9, 8)
		}).FillWidth().Grow(1).Gap(4).Label("导航").Changed() {
			w.confirm = ""

		}
	})
}

func heading(c *ui.Context, title string) {
	ui.Text(c, title).Role(ui.RoleHeading).FontSize(24).Bold().Grow(1)
}

func (w *window) view(c *ui.Context) {
	c.SetTheme(managerTheme(c))
	if w.toast != "" {
		c.Toast(w.toast)
		w.toast = ""
	}
	w.platformView(c)
}

func (w *window) sidebarView(c *ui.Context) {
	ui.Row(c).Fill().Background(c.Theme().Background).Children(func() {
		w.navigation(c)
		w.pageBody(c)
	})
}

func (w *window) pageBody(c *ui.Context) {
	ui.Column(c.Key(w.page)).Grow(1).FillHeight().MinWidth(0).AlignItems(ui.Center).Children(func() {
		if w.page == modelsPage && w.sourceTab == libraryTab && w.library.edit == nil && w.library.loadErr == nil {
			ui.Column(c.Key("models")).Fill().MaxWidth(800).Padding(24, 24, 0).Gap(16).Children(func() { w.modelView(c) })
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(800).AlignSelf(ui.Center).Padding(24).Gap(20).Children(func() {
				switch w.page {
				case modelsPage:
					w.modelView(c)
				case aboutPage:
					w.about(c)
				default:
					w.home(c)
				}
			})
		})
	})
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
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	w := &window{page: homePage, path: managerInitialPath(), library: loadModels(prefsFile())}
	w.desktop()
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
