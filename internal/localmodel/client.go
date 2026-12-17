// Package localmodel discovers models without sending prompts.
package localmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Anthropic = "Anthropic Messages"
	OpenAI    = "OpenAI Chat Completions"
	maxBody   = 1 << 20
)

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,255}$`)
var workspaceModelID = regexp.MustCompile(`^[!-~]{1,256}$`)
var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func ValidID(id string) bool { return modelID.MatchString(id) }

// ValidWorkspaceID uses the same printable ASCII range as the local catalog.
func ValidWorkspaceID(id string) bool { return workspaceModelID.MatchString(id) }

var client = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		DisableCompression:     true,
		MaxResponseHeaderBytes: 64 << 10,
		IdleConnTimeout:        30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// BaseURL validates a local service and returns its canonical API prefix.
func BaseURL(base string) (string, error) {
	return apiPrefix(base, false)
}

func apiPrefix(base string, remoteCatalog bool) (string, error) {
	base = strings.TrimSpace(base)
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(base, "?#%") {
		return "", errors.New("请填写 HTTP 或 HTTPS 地址，不要包含凭据或查询参数。")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" && (u.Scheme == "http" || !remoteCatalog) {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if !ip.IsLoopback() && !(remoteCatalog && u.Scheme == "https") {
		if remoteCatalog {
			return "", errors.New("远程模型目录需要 HTTPS 地址。")
		}
		return "", errors.New("仅支持本机地址，如 localhost、127.0.0.1 或 [::1]。")
	}
	if err != nil {
		if strings.HasPrefix(u.Host, "[") || len(host) > 253 {
			return "", errors.New("模型服务主机名无效")
		}
		for label := range strings.SplitSeq(host, ".") {
			if !dnsLabel.MatchString(label) {
				return "", errors.New("模型服务主机名无效")
			}
		}
	} else if ip.Is6() {
		if !strings.HasPrefix(u.Host, "[") {
			return "", errors.New("请用方括号包住 IPv6 地址。")
		}
		host = "[" + ip.String() + "]"
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("端口号应在 1 到 65535 之间。")
		}
		if !(port == 80 && u.Scheme == "http" || port == 443 && u.Scheme == "https") {
			host += ":" + strconv.FormatUint(port, 10)
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("请在冒号后填写端口号。")
	}
	switch strings.TrimSuffix(u.Path, "/") {
	case "", "/v1":
	default:
		return "", errors.New("请填写服务根地址或以 /v1 结尾的地址。")
	}
	return u.Scheme + "://" + host + "/v1", nil
}

// The library accepts manual IDs, while a workspace requires a complete,
// unambiguous catalog matching the runtime's page size and ID format.
func (key APIKey) Catalog(ctx context.Context, base, protocol string) ([]string, error) {
	return key.fetch(ctx, base, protocol, false, client)
}

func (key APIKey) CustomCatalog(ctx context.Context, base string) ([]string, error) {
	return key.customCatalog(ctx, base, client)
}

func (key APIKey) customCatalog(ctx context.Context, base string, h *http.Client) ([]string, error) {
	protocol := Anthropic
	if key.Value != "" && key.Mode != XAPIKey {
		protocol = OpenAI
	}
	return key.fetch(ctx, base, protocol, true, h)
}

func (key APIKey) fetch(ctx context.Context, base, protocol string, workspace bool, h *http.Client) ([]string, error) {
	address, err := apiPrefix(base, workspace)
	if err != nil {
		return nil, err
	}
	address += "/models"
	valid := modelID
	if workspace {
		address += "?limit=100"
		valid = workspaceModelID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	switch protocol {
	case Anthropic:
		req.Header.Set("anthropic-version", "2023-06-01")
	case OpenAI:
	default:
		return nil, errors.New("请选择接口协议。")
	}
	req.Header.Set("Accept", "application/json")
	if err := key.apply(req); err != nil {
		return nil, err
	}
	res, err := h.Do(req)
	if err != nil {
		return nil, errors.New("连接失败，请检查服务地址、端口和 HTTPS 证书。")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("认证失败（HTTP %d），请检查 API Key、认证方式和模型权限。", res.StatusCode)
	}
	if workspace && res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型目录返回 HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, errors.New("读取模型目录失败，请重试。")
	}
	if len(body) > maxBody {
		return nil, errors.New("模型目录超过 1 MiB。")
	}
	var page struct {
		Type    string
		Error   *struct{ Message string }
		Data    []struct{ ID string }
		HasMore bool `json:"has_more"`
	}
	err = json.Unmarshal(body, &page)
	if err == nil && page.Error != nil {
		if workspace || key.Value != "" {
			return nil, fmt.Errorf("模型服务返回错误（HTTP %d）", res.StatusCode)
		}
		return nil, fmt.Errorf("模型服务返回错误（HTTP %d） %.512q", res.StatusCode, page.Error.Message)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || page.Type == "error" {
		return nil, fmt.Errorf("获取模型目录失败（HTTP %d），可手动填写模型 ID。", res.StatusCode)
	}
	if err != nil || len(page.Data) == 0 || page.HasMore {
		return nil, errors.New("服务未返回完整的模型目录。")
	}
	ids := make([]string, 0, len(page.Data))
	seen := make(map[string]bool, len(page.Data))
	for _, item := range page.Data {
		if key.Value != "" && strings.Contains(item.ID, key.Value) {
			return nil, errors.New("模型目录包含敏感信息，已拒绝显示。")
		}
		if !valid.MatchString(item.ID) || workspace && seen[item.ID] {
			return nil, errors.New("目录包含无效或重复的模型 ID。")
		}
		if !seen[item.ID] {
			ids = append(ids, item.ID)
			seen[item.ID] = true
		}
	}
	return ids, nil
}
