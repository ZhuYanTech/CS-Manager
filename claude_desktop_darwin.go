package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const claudeDesktopID = "com.anthropic.claudefordesktop"
const claudeDesktopRequirement = `=identifier "` + claudeDesktopID + `" and anchor apple generic and certificate leaf[subject.OU] = "Q6L2SF6YDW"`

// Launch the bundle we verified by path. A bundle ID alone may also match
// another installation in Launch Services.
func verifiedClaudeDesktop(ctx context.Context, apps []mygo.InstalledApp) (mygo.InstalledApp, error) {
	found := false
	for _, app := range apps {
		if app.ID != claudeDesktopID {
			continue
		}
		found = true
		path := app.Path
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".app") ||
			strings.Contains(path, "/.") || strings.Contains(strings.ToLower(path), ".app/") {
			continue
		}
		if real, err := filepath.EvalSymlinks(path); err != nil || real != path {
			continue
		}
		if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "-R", claudeDesktopRequirement, path).Run() == nil {
			return app, nil
		}
		if ctx.Err() != nil {
			return mygo.InstalledApp{}, errors.New("验证 Claude 桌面端超时，请重试")
		}
	}
	if found {
		return mygo.InstalledApp{}, errors.New("无法验证 Claude 桌面端的官方签名，请检查安装")
	}
	return mygo.InstalledApp{}, errors.New("未找到 Claude 桌面端，请先安装 Claude")
}

func (w *window) openClaudeDesktop() {
	w.job(&w.homeTask, reading, "正在验证 Claude 桌面端…", func() (func(), error) {
		apps, err := listMacApps()
		if err != nil {
			return nil, errors.New("无法读取应用列表，请重试")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		app, err := verifiedClaudeDesktop(ctx, apps)
		if err != nil {
			return nil, err
		}
		if mygo.Shell.LaunchApp(app) != nil {
			return nil, errors.New("无法打开 Claude 桌面端，请检查安装")
		}
		return nil, nil
	})
}
