package main

import (
	"context"
	"errors"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (w *window) refresh() {
	old := w.path
	w.job(&w.homeTask, reading, "正在检查本机安装和版本…", func() (func(), error) {
		p := installedPath()
		s, err := checkOfficial(context.Background(), p)
		return func() {
			w.path, w.state, w.ready = p, s, err == nil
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

func (w *window) homeHeader(c *ui.Context, label string) {
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		heading(c, homePage)
		ui.Button(c.Key("check"), label).Disabled(w.homeTask.busy()).OnClick(w.refresh)
	})
	w.homeTask.feedback(c)
}

// A single summary pairs the current state with the action it permits.
func summary(c *ui.Context, title, detail string, actions func()) {
	ui.Row(c).FillWidth().Padding(18).Gap(12).Radius(12).Background(c.Theme().Surface).Children(func() {
		ui.Column(c).Grow(1).Gap(6).Children(func() {
			ui.Text(c, title).FillWidth().FontSize(17).Bold()
			if detail != "" {
				ui.Text(c, detail).FillWidth().LineHeight(1.4)
			}
		})
		if actions != nil {
			actions()
		}
	})
}

func detailRow(c *ui.Context, label, value string, action func()) {
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, label).Width(76).TextColor(c.Theme().TextMuted)
		ui.Text(c, value).Grow(1).Selectable().LineHeight(1.4)
		if action != nil {
			action()
		}
	})
}

func (w *window) checkManager() {
	w.job(&w.managerTask, reading, "正在查询 npm…", func() (func(), error) {
		v, err := npmVersion(context.Background())
		if err != nil {
			return w.managerCheckError(err)
		}
		installed, err := npmInstalledVersion(context.Background())
		if err != nil {
			return w.managerCheckError(err)
		}
		return func() { w.npmInstalled = installed; w.setManagerVersion(v) }, nil
	})
}

func (w *window) managerCheckError(err error) (func(), error) {
	if errors.Is(err, errNPMUnpublished) {
		return func() { w.setManagerVersion(""); w.npmStatus = err.Error() }, nil
	}
	return func() { w.setManagerVersion("") }, err
}

func (w *window) setManagerVersion(v string) {
	w.npmLatest, w.npmStatus, w.npmAvailable = v, "", false
	if v != "" {
		cmp, err := compareVersions(v, strings.TrimSpace(buildVersion))
		installed, installedErr := compareVersions(w.npmInstalled, v)
		switch {
		case cmp > 0 && installedErr == nil && installed >= 0:
			w.npmStatus = "全局包已安装 " + w.npmInstalled + "。请退出管理器，再通过 cs-manager 启动新版。"
		case err != nil:
			w.npmStatus = "无法比较当前版本与 npm 版本 " + v
		case cmp > 0:
			w.npmAvailable, w.npmStatus = true, "可更新到 "+v
		case cmp == 0:
			w.npmStatus = "已是最新版本"
		default:
			w.npmStatus = "当前版本高于 npm 版本 " + v
		}
	}
}

func (w *window) about(c *ui.Context) {
	a := &w.managerTask
	current := strings.TrimSpace(buildVersion)
	ui.Row(c).FillWidth().Children(func() { heading(c, aboutPage) })
	a.feedback(c)
	status := w.npmStatus
	if status == "" {
		status = "通过 npm 检查新版本。"
	}
	available := w.npmAvailable
	summary(c, "CS Manager "+current, status, func() {
		button := ui.PrimaryButton
		if available {
			button = ui.Button
		}
		button(c.Key("npm-check"), "检查管理器更新").Disabled(a.busy()).OnClick(w.checkManager)
	})
	detailRow(c, "更新通道", "npm  "+npmPackage, nil)
	if available {
		ui.Text(c, "新版会安装到 npm 全局目录。下次请通过 cs-manager 启动。").FillWidth()
		ui.PrimaryButton(c.Key("npm-update"), "通过 npm 更新").AlignSelf(ui.Start).Disabled(a.busy()).OnClick(func() {
			v := w.npmLatest
			w.job(a, changing, "正在更新 npm 包…", func() (func(), error) {
				if err := upgradeManager(context.Background(), v); err != nil {
					return w.managerCheckError(err)
				}
				return func() {
					w.npmInstalled = v
					w.setManagerVersion(v)
				}, nil
			})
		})
	}
}
