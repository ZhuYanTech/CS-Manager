package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func officialWorkspaceLink(ctx context.Context, app string) (string, error) {
	cli, err := verifiedInstanceCLI(ctx, app, false)
	if err != nil {
		return "", err
	}
	return localWindowURL(ctx, cli)
}

// Use the CLI-issued, short-lived link for the exact running origin. Never
// persist it, print it, or put it on another process's command line.
func localWindowURL(ctx context.Context, cli string) (string, error) {
	if err := controlInstance(ctx, cli, "start"); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var info struct {
		Running bool
		Port    int
	}
	raw, err := instanceCommand(ctx, cli, "status").Output()
	if err != nil || json.Unmarshal(raw, &info) != nil || !info.Running || info.Port < 1 || info.Port > 65535 {
		return "", errors.New("无法核实本地实例的监听端口")
	}
	raw, err = instanceCommand(ctx, cli, "url").Output()
	if err != nil {
		return "", errors.New("无法获取本地实例的临时链接")
	}
	return checkedWindowURL(strings.TrimSpace(string(raw)), info.Port)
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
			w.notice = "工作区页面加载失败，可重试或改用浏览器。"
			w.win.Invalidate()
		}
	})
	if err := win.Page().LoadURL(target); err != nil {
		win.Close()
		w.notice = "无法打开工作区，可重试或改用浏览器。"
	}
}

func (w *window) closeWorkspaceWindow(kind string) {
	if win := w.workspaces[kind]; win != nil {
		win.Close()
	}
}
