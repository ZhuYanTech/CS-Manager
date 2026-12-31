package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/unix"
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

// Keep only the origin of the verified launch URL. Its path and query may
// contain a single-use credential. Loopback aliases are distinct web origins.
func officialWorkspaceExternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "claude.ai", "platform.claude.com", "console.anthropic.com":
		return true
	default:
		return false
	}
}

func workspaceDownloadOrigin(raw string) string {
	if len(raw) > len("blob:") && strings.EqualFold(raw[:len("blob:")], "blob:") {
		raw = raw[len("blob:"):]
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || strings.ContainsAny(raw, "\\\"<> \r\n\t") || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.ToLower(u.Host)
	port := u.Port()
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return ""
		}
		host = strings.TrimSuffix(host, ":"+port)
		port = strconv.FormatUint(n, 10)
	}
	switch host {
	case "localhost", "127.0.0.1", "[::1]":
	default:
		return ""
	}
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return ""
	}
	if port != "" && !(u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443") {
		host += ":" + port
	}
	return u.Scheme + "://" + host
}

// MyGo invokes the Darwin download delegates and window lifecycle callbacks
// on the main thread. Each window owns its pending destinations. WebKit may
// ask twice for the same path before the first file exists on disk.
type workspaceDownloads struct {
	manager                    *window
	origin, downloads, staging string
	pending                    map[string]string
	reserved                   map[string]bool // includes destinations being published
	closed                     bool
	link                       func(string, string) error
	reveal                     func(string)
	failed, unsupported        func()
	post                       func(func())
}

func (d *workspaceDownloads) start(e *mygo.DownloadEvent) {
	if d.closed {
		e.PreventDefault()
		return
	}
	// Workspace artifacts are Blob downloads. MyGo v0.10.0 exposes only a
	// WKDownload's original URL, not every redirect; refusing ordinary HTTP(S)
	// downloads keeps a same-origin attachment from redirecting elsewhere.
	blob := len(e.URL) > len("blob:") && strings.EqualFold(e.URL[:len("blob:")], "blob:")
	if !blob || d.origin == "" || workspaceDownloadOrigin(e.URL) != d.origin {
		e.PreventDefault()
		d.unsupported()
		return
	}
	if !pathInside(d.downloads, e.Path) {
		e.PreventDefault()
		d.failed()
		return
	}
	if d.staging == "" {
		var err error
		d.staging, err = os.MkdirTemp(d.downloads, ".cs-manager-downloads-")
		if err != nil {
			e.PreventDefault()
			d.failed()
			return
		}
	}
	destination, err := d.reserve(e.Path)
	if err != nil {
		e.PreventDefault()
		d.failed()
		return
	}
	stage, err := os.CreateTemp(d.staging, "artifact-*.part")
	if err != nil {
		e.PreventDefault()
		delete(d.reserved, destination)
		d.failed()
		return
	}
	stagePath := stage.Name()
	if err := stage.Close(); err != nil || os.Remove(stagePath) != nil {
		e.PreventDefault()
		delete(d.reserved, destination)
		_ = os.Remove(stagePath)
		d.failed()
		return
	}
	// WebKit writes to a private, unpredictable path. It never receives the
	// user's final destination, so its unconditional preflight removal cannot
	// race with and delete a file another app just created in Downloads.
	e.Path = stagePath
	d.pending[stagePath] = destination
}

func (d *workspaceDownloads) done(result *mygo.Download) {
	destination, ok := d.pending[result.Path]
	if !ok {
		return
	}
	delete(d.pending, result.Path)
	if result.Err != nil {
		delete(d.reserved, destination)
		_ = os.Remove(result.Path)
		d.failed() // Native error descriptions can contain the entire URL.
		return
	}
	// Publishing can copy and sync a large file. Keep the destination reserved
	// and block normal quit until the worker has finished and cleaned up.
	d.manager.publishingDownloads++
	go func(stage string) {
		path, err := d.publish(stage, destination)
		d.post(func() {
			delete(d.reserved, destination)
			d.removeClosedStaging()
			d.manager.publishingDownloads--
			if err != nil {
				d.failed()
				return
			}
			d.reveal(path)
		})
	}(result.Path)
}

func pathInside(root, path string) bool {
	if root == "" || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func numberedDownloadPath(path string, n int) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + " (" + strconv.Itoa(n) + ")" + ext
}

func (d *workspaceDownloads) reserve(path string) (string, error) {
	base := path
	for n := 2; ; n++ {
		_, err := os.Lstat(path)
		switch {
		case err == nil || d.reserved[path]:
			path = numberedDownloadPath(base, n)
		case errors.Is(err, fs.ErrNotExist):
			d.reserved[path] = true
			return path, nil
		default:
			return "", err
		}
	}
}

func (d *workspaceDownloads) publish(stage, destination string) (string, error) {
	defer os.Remove(stage)
	base := destination
	for n := 2; ; n++ {
		if err := d.link(stage, destination); err == nil {
			return destination, nil
		} else if errors.Is(err, fs.ErrExist) {
			destination = numberedDownloadPath(base, n)
			continue
		}
		if err := copyWorkspaceDownload(stage, destination); err == nil {
			return destination, nil
		} else if errors.Is(err, fs.ErrExist) {
			destination = numberedDownloadPath(base, n)
			continue
		} else {
			return "", err
		}
	}
}

func copyWorkspaceDownload(stage, destination string) (err error) {
	source, err := os.Open(stage)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	// Build a fully synced and quarantined file under an unpredictable hidden
	// name, then publish it atomically without replacing an existing download.
	// A failed copy never exposes or removes the requested final pathname.
	target, err := os.CreateTemp(filepath.Dir(destination), ".cs-manager-download-*.part")
	if err != nil {
		return err
	}
	temp := target.Name()
	closed, published := false, false
	defer func() {
		if !closed {
			if closeErr := target.Close(); err == nil {
				err = closeErr
			}
		}
		if !published {
			_ = os.Remove(temp)
		}
	}()
	if _, err = io.Copy(target, source); err != nil {
		return err
	}
	if err = target.Sync(); err != nil {
		return err
	}
	if err = target.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err = copyWorkspaceQuarantine(stage, temp); err != nil {
		return err
	}
	if err = target.Close(); err != nil {
		closed = true
		return err
	}
	closed = true
	if err = unix.RenameatxNp(unix.AT_FDCWD, temp, unix.AT_FDCWD, destination, unix.RENAME_EXCL); err != nil {
		return err
	}
	published = true
	return nil
}

func copyWorkspaceQuarantine(source, destination string) error {
	const attribute = "com.apple.quarantine"
	size, err := unix.Getxattr(source, attribute, nil)
	if errors.Is(err, unix.ENOATTR) || errors.Is(err, unix.ENOTSUP) {
		return nil
	}
	if err != nil {
		return err
	}
	value := make([]byte, size)
	if _, err := unix.Getxattr(source, attribute, value); err != nil {
		return err
	}
	return unix.Setxattr(destination, attribute, value, 0)
}

func (d *workspaceDownloads) close() {
	if d.closed {
		return
	}
	d.closed = true
	for stage, destination := range d.pending {
		_ = os.Remove(stage)
		delete(d.reserved, destination)
	}
	clear(d.pending)
	d.removeClosedStaging()
}

func (d *workspaceDownloads) removeClosedStaging() {
	// Only workers own reservations after close. Each removes its own file.
	// Never recursively delete unexpected files inside Downloads.
	if d.closed && len(d.reserved) == 0 && d.staging != "" {
		_ = os.Remove(d.staging)
	}
}

var revealWorkspaceDownload = mygo.Shell.ShowItemInFolder

func (w *window) openWorkspaceWindow(target, kind string) {
	if w.workspaces[kind] != nil {
		return
	}
	origin := workspaceDownloadOrigin(target)
	if origin == "" {
		w.homeTask.notice = "无法核实工作区地址，请重试。"
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: "Claude Science · " + kind, Width: 1120, Height: 780,
		Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession(), UserAgentSuffix: "CSManagerWorkspace/1"},
	})
	if w.workspaces == nil {
		w.workspaces = make(map[string]*mygo.Window)
	}
	w.workspaces[kind] = win
	page := win.Page()
	page.SetWindowOpenHandler(func(request mygo.WindowOpenRequest) *mygo.WindowOptions {
		if request.UserInitiated && officialWorkspaceExternalURL(request.URL) {
			go mygo.Shell.OpenExternal(request.URL)
		}
		return nil
	})
	downloadRoot, _ := mygo.App.Path(mygo.PathDownloads)
	downloads := workspaceDownloads{
		manager: w, origin: origin, downloads: downloadRoot,
		pending: make(map[string]string), reserved: make(map[string]bool),
		link: os.Link, reveal: revealWorkspaceDownload, post: mygo.RunOnMain,
		unsupported: func() {
			if w.win != nil && !w.win.IsDestroyed() {
				w.homeTask.notice = "原生窗口只保存本工作区生成的产物；普通链接请在网页端打开。"
				w.win.Show()
				w.win.Invalidate()
			}
		},
		failed: func() {
			if w.win != nil && !w.win.IsDestroyed() {
				w.homeTask.notice = "工作区文件下载失败，请重试。"
				w.win.Show()
				w.win.Invalidate()
			}
		},
	}
	offStart := page.OnWillDownload(downloads.start)
	offDone := page.OnDownloadDone(downloads.done)
	win.OnClosed(func() {
		offStart()
		offDone()
		downloads.close()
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
			if w.win != nil && !w.win.IsDestroyed() {
				w.win.Invalidate()
			}
		}
	})
	if err := page.LoadURL(target); err != nil {
		win.Close()
		w.homeTask.notice = "无法打开工作区，可重试或改用浏览器。"
	}
}

func (w *window) closeWorkspaceWindow(kind string) {
	if win := w.workspaces[kind]; win != nil {
		win.Close()
	}
}
