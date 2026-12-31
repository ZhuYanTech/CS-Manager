package desktop

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/selfupdate"
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type managerUpdates struct {
	updatesOff, showUpdateStatus, promptPending bool
	updateDeadline                              time.Time
	restartVersion                              string
	restartCommand                              *exec.Cmd
}

// A missing opt-out marker enables checks. Older versions can still read and
// write the list of models without overwriting this independent preference.
func (w *window) updateMarker() string {
	if w.library.file == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(w.library.file), "auto-update.disabled")
}

func (w *window) startManagerUpdates() {
	go selfupdate.PruneCaches(buildVersion)
	// MyGo stops accepting second-instance messages before our OnQuit hook.
	// The fresh process then waits for the old process to release its lock.
	mygo.App.OnQuitCanceled(func() { w.restartCommand = nil })
	mygo.App.OnQuit(func() {
		if cmd := w.restartCommand; cmd != nil {
			if err := cmd.Start(); err != nil {
				log.Printf("请运行 cs-manager 启动新版。%v", err)
				return
			}
			_ = cmd.Process.Release()
		}
	})
	w.checkManagerOnStartup()
}

func (w *window) checkManagerOnStartup() {
	file := w.updateMarker()
	_, err := os.Lstat(file)
	w.updatesOff = file == "" || !errors.Is(err, os.ErrNotExist)
	if !w.updatesOff {
		w.showUpdateStatus = true
		w.checkManager()
	}
}

func (w *window) setAutoCheck(enabled bool) error {
	file := w.updateMarker()
	if file == "" {
		return errors.New("无法定位更新设置。")
	}
	if enabled {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			err = f.Close()
		}
		if err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		w.showUpdateStatus = false
		w.promptPending = false
	}
	w.updatesOff = !enabled
	return nil
}

func (w *window) checkManager() {
	startup := w.showUpdateStatus && w.updateDeadline.IsZero()
	w.job(&w.managerTask, reading, "正在检查更新…", func() (func(), error) {
		v, err := selfupdate.LatestVersion(context.Background())
		if err != nil {
			return w.managerCheckError(err)
		}
		var installed string
		if order, _ := versions.Compare(v, strings.TrimSpace(buildVersion)); order > 0 {
			installed, err = selfupdate.InstalledVersion(context.Background())
			if err != nil {
				return w.managerCheckError(err)
			}
		}
		return func() {
			w.npmInstalled = installed
			w.setManagerVersion(v)
			w.promptPending = (!startup || !w.updatesOff) && (w.npmAvailable || w.restartVersion != "")
		}, nil
	})
}

func (w *window) managerCheckError(err error) (func(), error) {
	if errors.Is(err, selfupdate.ErrUnpublished) {
		return func() { w.setManagerVersion(""); w.npmStatus = err.Error() }, nil
	}
	return func() { w.setManagerVersion("") }, err
}

func (w *window) setManagerVersion(v string) {
	w.npmLatest, w.npmStatus, w.npmAvailable = v, "", false
	w.restartVersion, w.promptPending = "", false
	if v == "" {
		return
	}
	cmp, err := versions.Compare(v, strings.TrimSpace(buildVersion))
	installed, installedErr := versions.Compare(w.npmInstalled, v)
	switch {
	case err != nil:
		w.npmStatus = "无法比较当前版本与 npm 版本 " + v
	case cmp > 0 && installedErr == nil && installed >= 0:
		w.restartVersion = w.npmInstalled
		w.npmStatus = "已安装 " + w.npmInstalled + "，可通过 cs-manager 启动新版。"
	case cmp > 0:
		w.npmAvailable, w.npmStatus = true, "可更新到 "+v
	case cmp == 0:
		w.npmStatus = "已是最新版本"
	default:
		w.npmStatus = "当前版本高于 npm 版本 " + v
	}
}

func (w *window) updateIndicator(c *ui.Context) {
	if (!w.showUpdateStatus || w.updatesOff) && w.managerTask.operation != changing {
		return
	}
	text := w.npmStatus
	if w.managerTask.busy() {
		text = w.managerTask.notice
	} else {
		if w.managerTask.failed {
			text = "暂时无法检查更新"
		}
		if w.updateDeadline.IsZero() {
			w.updateDeadline = c.Now().Add(4 * time.Second)
		}
		left := w.updateDeadline.Sub(c.Now())
		if left <= 0 {
			w.showUpdateStatus = false
			return
		}
		c.After(left)
	}
	ui.Row(c.Key("manager-update-status")).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, updateIcon).Size(15, 15).TextColor(c.Theme().Accent)
		ui.Text(c, text).FontSize(12).SingleLine().MinWidth(0).Tooltip(text).TextColor(c.Theme().TextMuted).Role(ui.RoleStatus)
	})
}

const releaseNotesURL = "https://github.com/ZhuYanTech/CS-Manager/releases"

var historyIcon = lineIcon(`<path d="M3 4v5h5M3.6 9a9 9 0 1 1 .4 7M12 7v5l3 2"/>`)

func (w *window) about(c *ui.Context) {
	a, t := &w.managerTask, c.Theme()
	launchGroup(c.Key("manager-update")).Padding(10, 14).Gap(6).Shrink(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, updateIcon).Size(18, 18).TextColor(t.Accent)
			ui.Text(c, "系统更新").FontSize(16).Bold()
			ui.Text(c, "v"+strings.TrimSpace(buildVersion)).FontSize(13).TextColor(t.TextMuted)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, historyIcon).Size(14, 14).TextColor(t.Accent)
				ui.Link(c.Key("release-notes"), "更新日志", releaseNotesURL).FontSize(13).Tooltip("在 GitHub 查看各版本的更新日志")
			})
			ui.Spacer(c)
			ui.Text(c, "自动检查更新").FontSize(13)
			auto := !w.updatesOff
			if ui.Switch(c.Key("manager-auto"), &auto).Label("自动检查更新").Changed() {
				if err := w.setAutoCheck(auto); err != nil {
					w.toast = "无法保存自动检查设置，请检查配置目录权限。"
				}
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			status := w.npmStatus
			if a.notice != "" {
				status = a.notice
			} else if status == "" {
				if w.updatesOff {
					status = "自动检查已关闭"
				} else {
					status = "每次启动时检查，确认后更新"
				}
			}
			color := t.TextMuted
			if a.failed {
				color = t.Danger
			}
			if a.busy() {
				ui.Spinner(c).Label("正在处理")
			}
			ui.Text(c, status).FontSize(13).TextColor(color).Grow(1).MinWidth(0).MaxLines(2).Tooltip(status).Role(ui.RoleStatus)
			iconButton(c.Key("npm-check"), "检查更新", reloadIcon, false).Height(30).Shrink(0).Disabled(a.busy()).OnClick(w.checkManager)
			if w.npmAvailable || w.restartVersion != "" {
				label := "通过 npm 更新"
				if w.restartVersion != "" {
					label = "立即重启"
				}
				iconButton(c.Key("npm-update"), label, updateIcon, true).Height(30).Shrink(0).Disabled(a.busy()).OnClick(func() { w.promptPending = true })
			}
		})
	})
}

func (w *window) updatePrompt(c *ui.Context) {
	if w.promptPending && w.confirm == "" && !w.blocksClose() && !w.managerTask.busy() {
		w.confirm, w.promptPending = "manager-update", false
	}
	if w.confirm != "manager-update" {
		return
	}
	version, action := w.npmLatest, "更新并重启"
	message := "将通过 npm 安装新版并自动重启管理器。请先保存工作。"
	if w.restartVersion != "" {
		version, action = w.restartVersion, "立即重启"
		message = "新版已安装。请先保存工作，重启后使用新版。"
	}
	w.ask(c, "manager-update", "发现 CS Manager "+version, message, action, func() {
		w.applyManagerUpdate(version)
	})
}

func (w *window) applyManagerUpdate(version string) {
	restart := w.restartVersion != ""
	w.job(&w.managerTask, changing, "正在准备新版…", func() (func(), error) {
		ctx := context.Background()
		if !restart {
			if err := selfupdate.Upgrade(ctx, version, buildVersion); err != nil {
				return func() { w.toast = err.Error() }, err
			}
		}
		cmd, err := selfupdate.VerifiedLaunch(ctx, version)
		if err != nil {
			return func() { w.toast = err.Error() }, err
		}
		return func() {
			w.npmInstalled = version
			w.setManagerVersion(version)
			if w.blocksClose() {
				w.toast = "当前操作结束后可在系统配置中重启。"
				return
			}
			w.restartCommand = cmd
			mygo.App.Quit()
		}, nil
	})
}
