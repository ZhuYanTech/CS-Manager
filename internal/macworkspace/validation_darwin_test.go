package macworkspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func (s workspaceSession) check(ctx context.Context, method, path, body string, headers http.Header, want int) ([]byte, error) {
	code, data, err := s.request(ctx, method, path, body, headers)
	if err != nil {
		return nil, err
	}
	if code != want {
		return nil, fmt.Errorf("%s %s 返回 HTTP %d，预期 %d", method, path, code, want)
	}
	return data, nil
}

type modelSettings struct {
	Default string                                    `json:"default_model_id"`
	Effort  string                                    `json:"default_effort"`
	Models  struct{ Anthropic []struct{ ID string } } `json:"models"`
}

func checkWorkspaceSession(ctx context.Context, app string, status daemonStatus, model string, restarted bool) error {
	origin := fmt.Sprintf("http://127.0.0.1:%d", status.Port)
	anon := workspaceSession{workspaceHTTP("tcp4", strings.TrimPrefix(origin, "http://")), origin}
	if !restarted {
		if _, err := anon.check(ctx, "GET", "/api/models", "", nil, 401); err != nil {
			return err
		}
		if _, err := anon.check(ctx, "GET", "/api/models", "", http.Header{"Host": {"invalid.local"}}, 403); err != nil {
			return err
		}
	}
	s, err := newWorkspaceSession(ctx, status)
	if err != nil {
		return err
	}
	data, err := s.check(ctx, "GET", "/api/models", "", nil, 200)
	if err != nil {
		return err
	}
	var settings modelSettings
	if json.Unmarshal(data, &settings) != nil || settings.Default != model || !slices.ContainsFunc(settings.Models.Anthropic, func(row struct{ ID string }) bool { return row.ID == model }) {
		return errors.New("工作区未加载所选模型")
	}
	if restarted {
		if settings.Effort != "low" {
			return errors.New("冷重启后模型设置未保留")
		}
		return nil
	}
	data, err = s.check(ctx, "GET", "/api/auth/status", "", nil, 200)
	if err != nil {
		return err
	}
	var auth struct {
		API           bool  `json:"api_mode"`
		Authenticated *bool `json:"authenticated"`
	}
	if json.Unmarshal(data, &auth) != nil || !auth.API || auth.Authenticated == nil || *auth.Authenticated {
		return errors.New("工作区身份状态异常")
	}
	const route = "/api/models/selection"
	body, _ := json.Marshal(map[string]string{"model": model, "effort": "low"})
	if _, err := s.check(ctx, "PUT", route, string(body), http.Header{"Origin": {"http://invalid.local"}}, 403); err != nil {
		return err
	}
	if _, err := s.check(ctx, "PUT", route, `{"model":""}`, nil, 400); err != nil {
		return err
	}
	data, err = s.check(ctx, "PUT", route, string(body), nil, 200)
	if err != nil {
		return err
	}
	var saved modelSettings
	if json.Unmarshal(data, &saved) != nil || saved.Default != model || saved.Effort != "low" {
		return errors.New("无法保存隔离模型设置")
	}
	if err := checkWorkspaceCLI(ctx, app, status, anon); err != nil {
		return err
	}
	return checkWorkspacePages(ctx, app, s)
}

func checkWorkspaceCLI(ctx context.Context, app string, status daemonStatus, anon workspaceSession) error {
	cli, err := science.BundledCLI(app)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	home := filepath.Dir(status.DataDir)
	statusCmd, err := workspaceCommand(ctx, cli, home, "status")
	if err != nil {
		return err
	}
	out, err := statusCmd.Output()
	var check daemonStatus
	if err != nil || json.Unmarshal(out, &check) != nil || !check.Running || check.Port != status.Port {
		return errors.New("CLI 状态与隔离后台不符")
	}
	urlCmd, err := workspaceCommand(ctx, cli, home, "url")
	if err != nil {
		return err
	}
	out, err = urlCmd.Output()
	if err != nil {
		return errors.New("CLI 未返回本地链接")
	}
	target, err := CheckLocalURL(strings.TrimSpace(string(out)), status.Port)
	if err != nil {
		return err
	}
	u, _ := url.Parse(target)
	anon.origin = "http://" + u.Host
	code, data, err := anon.request(ctx, "GET", "/?"+u.RawQuery, "", nil)
	if err != nil || code != 200 || !bytes.Contains(data, []byte("/api/auth/nonce")) {
		return errors.New("网页端未返回一次性登录表单")
	}
	return nil
}

func checkWorkspacePages(ctx context.Context, app string, s workspaceSession) error {
	assets := filepath.Join(app, "Contents/Resources/local-web-dist/assets")
	for stem, markers := range map[string][]string{
		"ProjectSettings":   {"Local API settings", `children:"Settings"`},
		"ControlPanelModal": {"Models are supplied by your local API."},
		"CapabilitiesPage":  {"servingStale", "Showing cached Claude directory connectors", "local-connector-directory-note"},
	} {
		files, err := filepath.Glob(filepath.Join(assets, stem+"-*-cs-local-*.js"))
		if err != nil || len(files) != 1 {
			return errors.New("无法定位工作区网页组件：" + stem)
		}
		data, err := s.check(ctx, "GET", "/assets/"+filepath.Base(files[0]), "", nil, 200)
		if err != nil {
			return err
		}
		for _, marker := range markers {
			if !bytes.Contains(data, []byte(marker)) {
				return errors.New("工作区网页组件不匹配：" + stem)
			}
		}
	}
	return nil
}
