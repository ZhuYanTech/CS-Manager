package main

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

var openExternal = mygo.Shell.OpenExternal

// Call only with a link verified against the running daemon's port. The
// system opens it in the user's browser without passing it in process args.
func openMacWeb(target string) error {
	if err := openExternal(target); err != nil {
		// Native errors can include the entire single-use login URL.
		return errors.New("无法打开网页端，请检查系统默认浏览器设置后重试")
	}
	return nil
}

// doMacInstance verifies the selected application before calling this.
func openOfficialWeb(ctx context.Context, app string, beforeOpen func()) error {
	cli, err := bundledCLI(app)
	if err != nil {
		return err
	}
	target, err := localWindowURL(ctx, cli)
	if err != nil {
		return err
	}
	if beforeOpen != nil {
		beforeOpen()
	}
	return openMacWeb(target)
}

// Use the CLI-issued, short-lived link for the exact running origin. Never
// persist it, print it, or put it on another process's command line.
func localWindowURL(ctx context.Context, cli string) (string, error) {
	startup, stop := context.WithTimeout(ctx, 45*time.Second)
	port, err := ensureInstance(startup, cli)
	stop()
	if err != nil {
		return "", err
	}
	if port < 1 || port > 65535 {
		return "", errors.New("无法核实本地实例的监听端口")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, err := instanceCommand(ctx, cli, "url").Output()
	if err != nil {
		return "", errors.New("无法获取本地实例的临时链接")
	}
	return checkedWindowURL(strings.TrimSpace(string(raw)), port)
}

func checkedWindowURL(raw string, port int) (string, error) {
	invalid := errors.New("本地实例未返回匹配监听地址的工作区链接")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || strings.ContainsAny(raw, "\\\"'<> \r\n\t") {
		return "", invalid
	}
	p := ":" + strconv.Itoa(port)
	switch u.Host {
	case "127.0.0.1" + p, "localhost" + p, "[::1]" + p:
		return raw, nil
	}
	return "", invalid
}

func checkedLocalWorkspaceURL(raw string, port int) (string, error) {
	target, err := checkedWindowURL(raw, port)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(target)
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || (u.Path != "" && u.Path != "/") || u.Fragment != "" ||
		len(query) != 1 || len(query["nonce"]) != 1 || query.Get("nonce") == "" {
		return "", errors.New("工作区未返回有效的一次性打开链接")
	}
	return target, nil
}

func (w *window) openWorkspaceWindow(target, kind string) {
	if w.workspaces[kind] != nil {
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: "Claude Science · " + kind, Width: 1120, Height: 780,
		Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession()},
	})
	if w.workspaces == nil {
		w.workspaces = make(map[string]*mygo.Window)
	}
	w.workspaces[kind] = win
	win.OnClosed(func() {
		if w.workspaces[kind] == win {
			delete(w.workspaces, kind)
			if w.win != nil && !w.win.IsDestroyed() {
				w.win.Invalidate()
			}
		}
	})
	win.Page().OnDidFailLoad(func(*mygo.LoadError) {
		if w.workspaces[kind] == win {
			delete(w.workspaces, kind)
			win.Close()
			w.homeTask.notice = "工作区页面加载失败，可重试或改用浏览器。"
			w.win.Invalidate()
		}
	})
	if err := win.Page().LoadURL(target); err != nil {
		win.Close()
		w.homeTask.notice = "无法打开工作区，可重试或改用浏览器。"
	}
}

func (w *window) closeWorkspaceWindow(kind string) {
	if win := w.workspaces[kind]; win != nil {
		win.Close()
	}
}
