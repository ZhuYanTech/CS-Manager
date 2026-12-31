package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	homePage   = "Claude Science"
	modelsPage = "模型配置"
	aboutPage  = "系统更新"
)

type window struct {
	macLauncher
	managerUpdates
	modelPicker
	setup                            installFlow
	win                              *mygo.Window
	post                             func(func())
	page, confirm, toast             string
	appearance                       int
	feedbackText                     string
	feedbackUntil                    time.Time
	homeTask, modelTask, managerTask activity
	refreshMenu                      func()
	afterSetup                       func()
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
	modelAnchor  int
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
			if a == &w.homeTask && w.afterSetup != nil && !w.preparingWindows() {
				start := w.afterSetup
				w.afterSetup = nil
				start()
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
	serviceIcon = navIcon("M3 5h18v10H3z M12 15v5m-5 0h10")
	updateIcon  = navIcon("M12 3v12 M7 10l5 5 5-5 M3 15v3a3 3 0 0 0 3 3h12a3 3 0 0 0 3-3v-3")
	starIcon    = navIcon("M12 2l3.1 6.4 7 1-5.1 5 1.2 7-6.2-3.3-6.2 3.3 1.2-7-5.1-5 7-1z")
	copyIcon    = navIcon("M10 8h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2z M15 5V4a1 1 0 0 0-1-1H5a2 2 0 0 0-2 2v9a1 1 0 0 0 1 1h1")
	editIcon    = navIcon("M4 16 17 3a2 2 0 0 1 3 0l1 1a2 2 0 0 1 0 3L8 20l-5 1z M14 6l4 4")
)

// A short result shares the status line instead of covering actions or the
// mode hint when switching pages.
func (w *window) feedbackLine(c *ui.Context) {
	ui.Text(c.Key("feedback"), w.feedbackText).SingleLine().MinWidth(0).MaxWidth(380).
		TextAlign(ui.Center).TextColor(accentInk(c.Theme())).FontSize(13).
		Role(ui.RoleStatus).Tooltip(w.feedbackText)
}

func (w *window) view(c *ui.Context) {
	active := w.currentTab()
	home := active != settingsTab
	if home {
		c.SetTheme(launcherTheme(c, w.workspaceMode == localWorkspaceMode))
	} else {
		c.SetTheme(managerTheme(c))
	}
	if w.toast != "" {
		w.feedbackText, w.toast = w.toast, ""
		w.feedbackUntil = c.Now().Add(4 * time.Second)
	}
	if w.feedbackText != "" {
		if left := w.feedbackUntil.Sub(c.Now()); left > 0 {
			c.After(left)
		} else {
			w.feedbackText = ""
		}
	}
	if w.preparingWindows() {
		w.preparationPage(c)
		return
	}
	w.pageFrame(c, active, func() {
		if home {
			w.home(c)
		} else {
			w.settings(c)
		}
	})
	w.updatePrompt(c)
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
	w.appearance = loadAppearance(w.library.file)
	mygo.Theme.SetSource(appearances[w.appearance].source)
	w.desktop()
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
