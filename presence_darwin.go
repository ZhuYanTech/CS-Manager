package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Finder does not inherit the user's command-line PATH.
func egoHelperPath() string {
	const bundleHelper = "Applications/ego lite.app/Contents/Frameworks/ego Framework.framework/Versions/Current/Helpers/ego-browser"
	home, _ := os.UserHomeDir()
	for _, path := range []string{"/" + bundleHelper, filepath.Join(home, bundleHelper), filepath.Join(home, ".local/bin/ego-browser")} {
		if info, err := os.Stat(path); filepath.IsAbs(path) && err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path
		}
	}
	return ""
}

// The CLI receives the ephemeral launch URL on stdin only. Never put a
// one-use URL in argv, a task name, a file, a toast, or the application log.
func egoRun(ctx context.Context, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	helper := egoHelperPath()
	if helper == "" {
		return "", errors.New("网页端需要安装 Ego Lite")
	}
	cmd := exec.CommandContext(ctx, helper, "nodejs")
	cmd.Stdin = strings.NewReader(script)
	cmd.WaitDelay = time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", errors.New("无法连接 Ego Lite，请确认已安装并启动")
	}
	return string(output), nil
}

func webSpace(mode, port int) string {
	if port <= 0 || port > 65535 {
		return ""
	}
	name := officialWorkspace
	if mode == localWorkspaceMode {
		name = localWorkspace
	}
	return fmt.Sprintf("Claude Science · %s · %d", name, port)
}

// Track only Manager's dedicated CS spaces, including across a Manager
// restart. Do not claim an existing user space or read its page contents.
func webPresence(ctx context.Context, ports [2]int) ([2]bool, error) {
	var result [2]bool
	names := [2]string{webSpace(0, ports[0]), webSpace(1, ports[1])}
	if names == [2]string{} {
		return result, nil
	}
	keys, _ := json.Marshal(names)
	output, err := egoRun(ctx, `const names=`+string(keys)+`;
const spaces = await listTaskSpaces();
console.log(JSON.stringify(names.map(name => !!name && spaces.some(s => s.name === name))));`)
	if err != nil || json.Unmarshal([]byte(output), &result) != nil {
		return result, errors.New("无法读取网页端状态")
	}
	return result, nil
}

// Hand the successfully opened tab to the user. The native E2E harness
// retains its own disposable tab until it has observed both states.
var deliverWebTab = "await space.finish({keep:['p1']});"

func openMacWeb(ctx context.Context, target string, mode int) error {
	u, err := url.Parse(target)
	if err != nil {
		return errors.New("网页地址无效")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || webSpace(mode, port) == "" {
		return errors.New("网页端口无效")
	}
	if _, err := checkedWindowURL(target, port); err != nil {
		return err
	}
	name, _ := json.Marshal(webSpace(mode, port))
	raw, _ := json.Marshal(target)
	output, err := egoRun(ctx, `const name=`+string(name)+`, link=`+string(raw)+`;
if ((await listTaskSpaces()).some(s=>s.name===name)) {
    console.log("CS_ALREADY_OPEN");
} else {
    const space=await createTaskSpace(name);
    const page=space.page("p1");
    try {
        await page.goto(link);
        if (new URL(await page.url()).origin !== new URL(link).origin) throw Error("unexpected address");
        `+deliverWebTab+`
        console.log("CS_OPENED");
    } catch {
        await space.finish({keep:[]});
        console.log("CS_LOAD_FAILED");
    }
}`)
	if err != nil {
		return err
	}
	if strings.Contains(output, "CS_ALREADY_OPEN") {
		return errors.New("网页端已打开")
	}
	if !strings.Contains(output, "CS_OPENED") {
		return errors.New("网页端加载失败，请重试")
	}
	return nil
}

func (w *window) observeLauncher(win *mygo.Window) {
	done := make(chan struct{})
	win.OnClosed(func() { close(done) })
	win.OnFocus(func() { w.probeLauncher() })
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				win.Update(func() {
					if w.win == win && !win.IsDestroyed() {
						w.probeLauncher()
					}
				})
			}
		}
	}()
}

// Closing a window, closing a tab, and stopping the daemon are independent.
// Poll process identities; only run status when the daemon changes.
func (w *window) probeLauncher() {
	if w.win == nil || w.probing || !w.ready || w.busy || w.page != homePage {
		return
	}
	w.probing = true
	win, path, builds, epoch := w.win, w.path, w.builds, w.generation
	s, local, prefs, web := w.state, w.escapeState, w.escapeSaved, w.web
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		list, err := macProcessList()
		other := otherActiveBuild(builds, path, list)
		if err == nil {
			s.Running, s.DesktopRunning = processesAt(path, list)
			cli := filepath.Join(path, "Contents/Resources/bin/claude-science")
			seen := strings.Contains("\n"+list, "\n"+cli+"\n")
			if s.Installed.Official && (s.LocalRunning == nil || seen != *s.LocalRunning) {
				if id, e := identifyApp(path); e == nil && id == s.Installed {
					if active, port, e := instanceEndpoint(ctx, cli); e == nil {
						s.LocalRunning, s.InstancePort = &active, port
					}
				}
			}
			if s.LocalRunning != nil && *s.LocalRunning {
				s.Running = true
			} else {
				s.InstancePort = 0
			}
			if l, e := escapeLayoutForUser(); e == nil {
				_, lockErr := os.Lstat(filepath.Join(l.home, ".claude-science", "operon.lock"))
				if (lockErr == nil) != local.Running || local.Unknown {
					if status, e := inspectEscapePrefs(ctx, prefs); e == nil {
						local = status
					}
				}
			}
			ports := [2]int{s.InstancePort, local.Port}
			if !strings.Contains(list, "/ego lite.app/Contents/MacOS/ego lite") {
				web = [2]bool{}
			} else if active, e := webPresence(ctx, ports); e == nil {
				web = active
			}
			for i, port := range ports {
				if port == 0 {
					web[i] = false
				}
			}
		}
		win.Update(func() {
			w.probing = false
			if err != nil || w.busy || w.generation != epoch || w.path != path || w.win != win {
				return
			}
			w.state.Running, w.state.DesktopRunning, w.state.LocalRunning, w.state.InstancePort = s.Running, s.DesktopRunning, s.LocalRunning, s.InstancePort
			w.otherRunning, w.escapeState, w.web = other, local, web
		})
	}()
}

func (w *window) appOpen() bool {
	if w.workspaceMode == localWorkspaceMode {
		return w.workspaces[localWorkspace] != nil
	}
	return w.state.DesktopRunning
}
func (w *window) webOpen() bool { return w.web[w.workspaceMode] }
func (w *window) backendRunning() bool {
	if w.workspaceMode == localWorkspaceMode {
		return w.escapeState.Running
	}
	return w.state.LocalRunning != nil && *w.state.LocalRunning && w.otherRunning == ""
}
