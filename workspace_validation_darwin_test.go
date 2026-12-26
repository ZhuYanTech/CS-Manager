package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Both cold launches use the same checks. A daemon-issued local session is
// sufficient for reading account status, even before official account sign-in.
func checkWorkspaceSession(ctx context.Context, app string, status daemonStatus, model string, _ bool) error {
	if err := checkWorkspaceCLI(ctx, app, status); err != nil {
		return err
	}
	s, err := newWorkspaceSession(ctx, status)
	if err != nil {
		return err
	}
	code, data, err := s.request(ctx, http.MethodGet, "/api/auth/status", "", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("读取工作区账号状态返回 HTTP %d", code)
	}
	var auth struct {
		Authenticated *bool `json:"authenticated"`
		APIMode       bool  `json:"api_mode"`
	}
	if json.Unmarshal(data, &auth) != nil || auth.Authenticated == nil || *auth.Authenticated || auth.APIMode {
		return errors.New("隔离工作区应处于官方账号未登录状态")
	}
	selection, err := json.Marshal(map[string]string{"model": model, "effort": "low"})
	if err != nil {
		return err
	}
	for _, action := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/models", ""},
		{http.MethodPut, "/api/models/selection", string(selection)},
	} {
		code, data, err := s.request(ctx, action.method, action.path, action.body, nil)
		if err != nil {
			return err
		}
		// The pinned daemon exposes its operation rejection as a generic JSON error.
		var failure struct{ Detail string }
		if code != http.StatusInternalServerError || json.Unmarshal(data, &failure) != nil || failure.Detail != "Internal server error" {
			return fmt.Errorf("未登录时 %s %s 返回 HTTP %d，预期模型操作失败", action.method, action.path, code)
		}
	}
	return nil
}

func checkWorkspaceCLI(ctx context.Context, app string, status daemonStatus) error {
	cli, err := bundledCLI(app)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	home := filepath.Dir(status.DataDir)
	out, err := workspaceCommand(ctx, cli, home, "status").Output()
	var check daemonStatus
	if err != nil || json.Unmarshal(out, &check) != nil || !check.Running || check.Port != status.Port {
		return errors.New("CLI 状态与隔离后台不符")
	}
	out, err = workspaceCommand(ctx, cli, home, "url").Output()
	if err != nil {
		return errors.New("CLI 未返回本地链接")
	}
	target, err := checkedLocalWorkspaceURL(strings.TrimSpace(string(out)), status.Port)
	if err != nil {
		return err
	}
	u, _ := url.Parse(target)
	anon := workspaceSession{workspaceHTTP("tcp4", "127.0.0.1:"+strconv.Itoa(status.Port)), "http://" + u.Host}
	code, _, err := anon.request(ctx, http.MethodGet, "/api/models", "", nil)
	if err != nil {
		return err
	}
	if code != http.StatusUnauthorized {
		return fmt.Errorf("无本机会话时模型目录返回 HTTP %d，预期 401", code)
	}
	code, data, err := anon.request(ctx, http.MethodGet, u.RequestURI(), "", nil)
	if err != nil || code != http.StatusOK || !bytes.Contains(data, []byte("/api/auth/nonce")) {
		return errors.New("网页端未返回一次性登录表单")
	}
	return nil
}
