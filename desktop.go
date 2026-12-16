package main

import (
	"bytes"
	"image/png"
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func trayPNG() ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, scienceIcon.Image(32, 32, nil))
	return buf.Bytes(), err
}

type menuAction func(id, label, page string, action func()) *mygo.MenuItem

// Menu callbacks run on the UI thread. Opening the window must not discard
// a draft or redirect an existing confirmation to another page.
func (w *window) trayMenu(show func()) *mygo.Menu {
	item := func(id, label, page string, action func()) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Click: func(*mygo.MenuItem, *mygo.Window) {
			if w.confirm == "" && page != "" {
				w.page = page
				show()
				if action != nil {
					action()
				}
				return
			}
			show()
		}}
	}
	items := []*mygo.MenuItem{item("show", "显示 CS Manager", "", nil), mygo.Separator()}
	items = append(items, w.launchMenu(item)...)
	items = append(items, item("check", "检查 Claude Science 状态", homePage, w.checkHome), item("models", modelsPage, modelsPage, nil))
	if len(w.library.items) != 0 {
		items = append(items, &mygo.MenuItem{ID: "copy", Label: "复制首选模型 ID", Click: func(*mygo.MenuItem, *mygo.Window) {
			if len(w.library.items) != 0 {
				mygo.Clipboard.WriteText(w.library.items[0].Model)
			}
		}})
	}
	return mygo.NewMenu(append(items, mygo.Separator(), item("update", "检查管理器更新", aboutPage, w.checkManager),
		&mygo.MenuItem{ID: "quit", Role: mygo.RoleQuit, Label: "退出 CS Manager"}))
}

func (w *window) attachTray(show func()) (*mygo.Tray, error) {
	icon, err := trayPNG()
	if err != nil {
		return nil, err
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "cs-manager", Icon: icon, IconIsTemplate: true, ToolTip: "CS Manager", Menu: w.trayMenu(show)})
	if err != nil {
		return nil, err
	}
	// Rebuild only when the available menu commands change.
	visibility := func() [2]bool { return [2]bool{w.state.Installed.Official, len(w.library.items) > 0} }
	last := visibility()
	w.refreshMenu = func() {
		if next := visibility(); next != last {
			last = next
			tray.SetMenu(w.trayMenu(show))
		}
	}
	return tray, nil
}

func (w *window) desktop() {
	var win *mygo.Window
	var quitting bool
	show := func() {
		if win == nil {
			return
		}
		if win.IsMinimized() {
			win.Restore()
		}
		win.Show()
		win.Focus()
		win.Invalidate()
	}
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if launchWorkspaceOnOpen(args) && w.confirm == "" {
			w.launchRequested()
		}
		show()
	})
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			show()
		}
	})
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Label: "文件", Submenu: []*mygo.MenuItem{{Role: mygo.RoleClose, Label: "关闭窗口"}}},
			{Role: mygo.RoleEditMenu, Label: "编辑"},
			{Role: mygo.RoleWindowMenu, Label: "窗口"},
		}))
	}
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "CS Manager", Width: 780, Height: 590, MinWidth: 690, MinHeight: 480, Content: ui.View(w.view)})
		w.win, w.post = win, win.Update
		w.observeLauncher(win)
		tray, err := w.attachTray(show)
		if err != nil {
			log.Printf("无法创建系统托盘，关闭窗口将退出管理器。%v", err)
		}
		win.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			if tray != nil {
				e.PreventDefault()
				win.Hide()
			} else if w.blocksClose() {
				e.PreventDefault()
				w.toast = "操作进行中，请在完成后退出。"
				win.Invalidate()
			}
		})
		w.refreshOnOpen()
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if !e.SessionEnding && w.blocksClose() {
			e.PreventDefault()
			w.toast = "操作进行中，请在完成后退出。"
			show()
			return
		}
		quitting = true
	})
	mygo.App.OnQuitCanceled(func() { quitting = false })
}
