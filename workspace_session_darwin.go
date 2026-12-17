package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Keep the native Host and Origin even when the workspace advertises localhost.
// The caller supplies the verified socket or numeric loopback endpoint. No DNS,
// proxies, redirects, or transport errors containing one-time URLs reach the UI.
func workspaceHTTP(network, address string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, address)
			},
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
		},
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func workspaceResponse(client *http.Client, req *http.Request) (int, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, errors.New("工作区本机会话请求失败")
	}
	defer resp.Body.Close()
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return 0, nil, errors.New("工作区响应异常或过大")
	}
	return resp.StatusCode, body, nil
}

func matchesDaemon(s daemonStatus, l daemonLock) bool {
	return s.Running && s.PID == l.PID && s.Port == l.Port && s.StartedAt == l.StartedAt && l.RequireToken && l.Sock == filepath.Join(s.DataDir, "daemon.sock")
}

// A nonce is obtained from the private Unix socket for exactly one consumer.
func workspaceLink(ctx context.Context, s daemonStatus) (string, error) {
	invalid := errors.New("工作区已变化或无法签发一次性链接，请刷新状态")
	lock, err := workspaceLock(s.DataDir)
	if err != nil || !matchesDaemon(s, lock) {
		return "", invalid
	}
	root, err := os.Lstat(s.DataDir)
	if err != nil || !root.IsDir() || root.Mode().Perm()&0077 != 0 || int(root.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return "", invalid
	}
	resolved, err := filepath.EvalSymlinks(s.DataDir)
	if err != nil || resolved != s.DataDir {
		return "", invalid
	}
	info, err := os.Lstat(lock.Sock)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return "", invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/nonce", nil)
	if err != nil {
		return "", invalid
	}
	code, raw, err := workspaceResponse(workspaceHTTP("unix", lock.Sock), req)
	var result struct {
		Host  string `json:"url_host"`
		Port  int    `json:"port"`
		Nonce string `json:"nonce"`
	}
	result.Host = "localhost"
	if err != nil || code != http.StatusOK || len(raw) > 16<<10 || json.Unmarshal(raw, &result) != nil || result.Port != s.Port || result.Nonce == "" {
		return "", invalid
	}
	switch result.Host {
	case "::1":
		result.Host = "[::1]"
	case "[::1]", "localhost", "127.0.0.1":
	default:
		return "", invalid
	}
	if current, err := workspaceLock(s.DataDir); err != nil || current != lock {
		return "", invalid
	}
	return checkedLocalWorkspaceURL(fmt.Sprintf("http://%s:%d/?nonce=%s", result.Host, s.Port, url.QueryEscape(result.Nonce)), s.Port)
}

type workspaceSession struct {
	client *http.Client
	origin string
}

func (s workspaceSession) csrf(u *url.URL) string {
	if s.client.Jar != nil {
		for _, cookie := range s.client.Jar.Cookies(u) {
			if cookie.Name == "operon_csrf" {
				return cookie.Value
			}
		}
	}
	return ""
}

func (s workspaceSession) request(ctx context.Context, method, path, body string, headers http.Header) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.origin+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("工作区请求格式无效")
	}
	req.Header.Set("Origin", s.origin)
	if token := s.csrf(req.URL); token != "" {
		req.Header.Set("X-Operon-Csrf", token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, values := range headers {
		if k == "Host" {
			req.Host = values[0]
		} else {
			req.Header[k] = values
		}
	}
	return workspaceResponse(s.client, req)
}

func newWorkspaceSession(ctx context.Context, status daemonStatus) (workspaceSession, error) {
	link, err := workspaceLink(ctx, status)
	if err != nil {
		return workspaceSession{}, err
	}
	u, _ := url.Parse(link)
	s := workspaceSession{workspaceHTTP("tcp4", "127.0.0.1:"+strconv.Itoa(status.Port)), "http://" + u.Host}
	s.client.Jar, _ = cookiejar.New(nil)
	form := url.Values{"nonce": {u.Query().Get("nonce")}, "dest": {"/"}}
	code, _, err := s.request(ctx, "POST", "/api/auth/nonce", form.Encode(), http.Header{
		"Content-Type": {"application/x-www-form-urlencoded"}, "Accept": {"text/html"},
	})
	if err != nil || (code != 200 && code != 302 && code != 303) {
		return workspaceSession{}, errors.New("工作区会话认证失败")
	}
	code, _, err = s.request(ctx, "GET", "/", "", nil)
	if err != nil || code != 200 || s.csrf(u) == "" {
		return workspaceSession{}, errors.New("工作区会话初始化失败")
	}
	return s, nil
}

func (s daemonStatus) idle() bool {
	return s.Running && s.ActiveFrames != nil && *s.ActiveFrames == 0 && s.ActiveConversations != nil && *s.ActiveConversations == 0
}

func shutdownWorkspace(ctx context.Context, app, home string, status daemonStatus) error {
	if !status.idle() {
		return errors.New("工作区仍有活动任务，请在任务结束后再停止")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	session, err := newWorkspaceSession(ctx, status)
	if err != nil {
		return err
	}
	// Re-check identity and activity after authentication. The daemon also
	// checks this generation and rejects dispatch while draining.
	current, err := inspectDaemon(ctx, app, home)
	if err != nil || !current.idle() || current.PID != status.PID || current.StartedAt != status.StartedAt || current.Port != status.Port || current.DataDir != status.DataDir {
		return errors.New("后台实例或活动状态已改变，未停止工作区")
	}
	code, _, err := session.request(ctx, "POST", "/daemon/shutdown", "", http.Header{"X-Release-Generation": {status.StartedAt}})
	if err != nil || code != http.StatusOK {
		return errors.New("停止工作区失败，请确认工作已保存且任务已结束")
	}
	_, err = waitForWorkspace(ctx, app, home, nil)
	return err
}
