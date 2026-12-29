// Package localmodel validates provider endpoints and reads model catalogs.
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
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	Anthropic       = "Anthropic Messages"
	OpenAI          = "OpenAI Chat Completions"
	Responses       = "OpenAI Responses"
	maxBody         = 1 << 20
	maxProviderBody = 8 << 20
)

var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,255}$`)
var workspaceModelID = regexp.MustCompile(`^[!-~]{1,256}$`)
var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var pathPart = regexp.MustCompile(`^[a-zA-Z0-9._~-]+$`)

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

type endpointKind int

const (
	localOnly endpointKind = iota
	workspaceCatalog
	provider
)

// BaseURL validates a local service and returns its canonical API prefix.
func BaseURL(base string) (string, error) {
	return apiPrefix(base, localOnly)
}

// ProviderBaseURL accepts a loopback endpoint or a remote HTTPS API gateway.
// It retains tenant path prefixes and adds /v1 only when missing.
func ProviderBaseURL(base string) (string, error) {
	return apiPrefix(base, provider)
}

func apiPrefix(base string, kind endpointKind) (string, error) {
	remoteCatalog := kind != localOnly
	base = strings.TrimSpace(base)
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(base, "?#%") || u.Host == "" {
		return "", errors.New("请填写 HTTP 或 HTTPS 地址，不要包含凭据或查询参数。")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" && (u.Scheme == "http" || !remoteCatalog) {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if !ip.IsLoopback() && !(remoteCatalog && u.Scheme == "https") {
		if remoteCatalog {
			return "", errors.New("远程服务需要 HTTPS 地址。")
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
	prefix := strings.TrimSuffix(u.Path, "/")
	if kind == provider && prefix != "" {
		for part := range strings.SplitSeq(strings.TrimPrefix(prefix, "/"), "/") {
			if !pathPart.MatchString(part) || part == "." || part == ".." {
				return "", errors.New("API 地址中的路径无效，请检查斜杠和特殊字符。")
			}
		}
		for _, endpoint := range []string{"/models", "/messages", "/chat/completions", "/responses"} {
			if strings.HasSuffix(prefix, endpoint) {
				return "", errors.New("请填写 API 基础地址，去掉末尾的 " + endpoint + "。")
			}
		}
	} else if prefix != "" && prefix != "/v1" {
		return "", errors.New("请填写服务根地址或以 /v1 结尾的地址。")
	}
	if !strings.HasSuffix(prefix, "/v1") {
		prefix += "/v1"
	}
	return u.Scheme + "://" + host + prefix, nil
}

// The library accepts manual IDs, while a workspace requires a complete,
// unambiguous catalog matching the runtime's page size and ID format.
func (key APIKey) Catalog(ctx context.Context, base, protocol string) ([]string, error) {
	return key.fetch(ctx, base, protocol, localOnly, client)
}

// ProviderCatalog sends a single GET, without initiating inference.
func (key APIKey) ProviderCatalog(ctx context.Context, base, protocol string) ([]string, error) {
	return key.fetch(ctx, base, protocol, provider, client)
}

func (key APIKey) CustomCatalog(ctx context.Context, base string) ([]string, error) {
	return key.customCatalog(ctx, base, client)
}

func (key APIKey) customCatalog(ctx context.Context, base string, h *http.Client) ([]string, error) {
	protocol := Anthropic
	if key.Value != "" && key.Mode != XAPIKey {
		protocol = OpenAI
	}
	return key.fetch(ctx, base, protocol, workspaceCatalog, h)
}

func (key APIKey) fetch(ctx context.Context, base, protocol string, kind endpointKind, h *http.Client) ([]string, error) {
	address, err := apiPrefix(base, kind)
	if err != nil {
		return nil, err
	}
	address += "/models"
	valid := modelID
	if kind == workspaceCatalog {
		address += "?limit=100"
		valid = workspaceModelID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if err := key.headers(req, protocol, kind); err != nil {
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
	if kind == workspaceCatalog && res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型目录返回 HTTP %d", res.StatusCode)
	}
	limit := maxBody
	if kind == provider {
		limit = maxProviderBody
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil {
		return nil, errors.New("读取模型目录失败，请重试。")
	}
	if len(body) > limit {
		return nil, fmt.Errorf("模型目录超过 %d MiB。", limit>>20)
	}
	var page struct {
		Type  string
		Error *struct{ Message string }
		Data  []struct {
			ID string
			// Other providers may return arbitrary values for these optional fields.
			Owner json.RawMessage `json:"owned_by"`
			Label json.RawMessage `json:"magpie_label"`
		}
		HasMore bool `json:"has_more"`
	}
	err = json.Unmarshal(body, &page)
	if err == nil && page.Error != nil {
		if kind != localOnly || key.Value != "" {
			return nil, fmt.Errorf("模型服务返回错误（HTTP %d）", res.StatusCode)
		}
		return nil, fmt.Errorf("模型服务返回错误（HTTP %d） %.512q", res.StatusCode, page.Error.Message)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || page.Type == "error" {
		return nil, fmt.Errorf("获取模型目录失败（HTTP %d），可手动填写模型 ID。", res.StatusCode)
	}
	if kind == provider && err == nil && len(page.Data) == 0 {
		return nil, errors.New("服务未列出模型，可手动填写模型 ID。")
	}
	if err != nil || len(page.Data) == 0 || page.HasMore {
		return nil, errors.New("服务未返回完整的模型目录。")
	}
	ids := make([]string, 0, len(page.Data))
	seen := make(map[string]bool, len(page.Data))
	type magpieRoute struct{ owner, label string }
	routes := make(map[string]magpieRoute)
	for _, item := range page.Data {
		if key.Value != "" && strings.Contains(item.ID, key.Value) {
			return nil, errors.New("模型目录包含敏感信息，已拒绝显示。")
		}
		if !valid.MatchString(item.ID) || kind == workspaceCatalog && seen[item.ID] {
			return nil, errors.New("目录包含无效或重复的模型 ID。")
		}
		if kind == provider {
			var route magpieRoute
			if len(item.Label) == 0 || len(item.Owner) == 0 ||
				json.Unmarshal(item.Label, &route.label) != nil || json.Unmarshal(item.Owner, &route.owner) != nil ||
				strings.TrimSpace(route.owner) == "" || strings.TrimSpace(route.label) == "" ||
				seen[item.ID] && routes[item.ID] != route {
				delete(routes, item.ID) // Conflicting metadata is not evidence of an alias.
			} else {
				routes[item.ID] = route
			}
		}
		if !seen[item.ID] {
			ids = append(ids, item.ID)
			seen[item.ID] = true
		}
	}
	// Magpie may advertise both a short alias and an owner-qualified route.
	// Keep the exact qualified ID in its original position, regardless of order.
	if len(routes) > 0 {
		ids = slices.DeleteFunc(ids, func(id string) bool {
			route, ok := routes[id]
			return ok && routes[route.owner+"/"+id] == route
		})
	}
	return ids, nil
}
