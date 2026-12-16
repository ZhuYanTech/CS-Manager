// Package localmodel connects to model services chosen in Manager.
package localmodel

import (
	"bytes"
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
	"unicode/utf8"
)

// Message is one user or assistant turn.
type Message struct{ Role, Content string }

const maxBody = 1 << 20

var dnsLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var modelID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,255}$`)

var client = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		DisableCompression:     true,
		MaxResponseHeaderBytes: 64 << 10,
		IdleConnTimeout:        30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func endpoint(base, resource string) (string, error) {
	return modelEndpoint(base, resource, false)
}

func modelEndpoint(base, resource string, remoteCatalog bool) (string, error) {
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(base, "?#%") {
		return "", errors.New("模型服务地址无效")
	}
	hostname := strings.ToLower(u.Hostname())
	if (u.Scheme == "http" || !remoteCatalog) && hostname == "localhost" {
		hostname = "127.0.0.1"
	}
	ip, ipErr := netip.ParseAddr(hostname)
	if (ipErr != nil || !ip.IsLoopback()) && (!remoteCatalog || u.Scheme != "https") {
		return "", errors.New("该地址需要使用远程 HTTPS 模型目录")
	}
	host := hostname
	if ipErr != nil {
		if strings.HasPrefix(u.Host, "[") || len(host) > 253 {
			return "", errors.New("模型服务主机名无效")
		}
		for _, label := range strings.Split(host, ".") {
			if !dnsLabel.MatchString(label) {
				return "", errors.New("模型服务主机名无效")
			}
		}
	} else if ip.Is6() {
		host = "[" + ip.String() + "]"
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("模型服务端口无效")
		}
		host += ":" + p
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("模型服务端口为空")
	}
	if ip.Is6() && !strings.HasPrefix(u.Host, "[") {
		return "", errors.New("IPv6 address must be bracketed")
	}
	switch strings.TrimSuffix(u.Path, "/") {
	case "", "/v1":
	default:
		return "", errors.New("请填写模型服务地址，可带 /v1")
	}
	return u.Scheme + "://" + host + "/v1/" + resource, nil
}

func (key APIKey) send(ctx context.Context, base, resource string, payload []byte, accept string) (*http.Response, error) {
	address, err := endpoint(base, resource)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	if payload != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Accept", accept)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := key.apply(req); err != nil {
		return nil, err
	}
	return client.Do(req)
}

func request(ctx context.Context, base, resource string, payload []byte, result any) error {
	res, err := (APIKey{}).send(ctx, base, resource, payload, "application/json")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return readJSON(res, result)
}

func readJSON(res *http.Response, result any) error {
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return errors.New("local API response exceeds size limit")
	}
	var envelope struct {
		Type  string
		Error *struct{ Message string }
	}
	err = json.Unmarshal(body, &envelope)
	if envelope.Error != nil && err == nil {
		return fmt.Errorf("local API HTTP %d: %.512q", res.StatusCode, envelope.Error.Message)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || envelope.Type == "error" {
		return fmt.Errorf("local API returned an error (HTTP %d)", res.StatusCode)
	}
	return json.Unmarshal(body, result)
}

// Catalog lists model IDs returned by the local models endpoint.
func Catalog(ctx context.Context, base string) ([]string, error) {
	return (APIKey{}).Catalog(ctx, base)
}

func (key APIKey) Catalog(ctx context.Context, base string) ([]string, error) {
	ids, err := key.catalog(ctx, base, "models", modelID)
	return ids, key.safeError(err)
}

// CustomCatalog discovers a complete model directory. This path sends only a GET,
// without redirects, cookies, inherited keys or proxy credentials.
func CustomCatalog(ctx context.Context, base string) ([]string, error) {
	return (APIKey{}).CustomCatalog(ctx, base)
}

func (key APIKey) CustomCatalog(ctx context.Context, base string) ([]string, error) {
	return key.customCatalog(ctx, base, client)
}

func (key APIKey) customCatalog(ctx context.Context, base string, httpClient *http.Client) ([]string, error) {
	address, err := modelEndpoint(base, "models?limit=100", true)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("模型服务地址无效")
	}
	req.Header.Set("Accept", "application/json")
	if key.Value == "" || key.Mode == XAPIKey {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if err := key.apply(req); err != nil {
		return nil, err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, errors.New("连接失败，请检查地址、网络和 HTTPS 证书")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("认证失败（HTTP %d），请检查 API Key、认证方式和模型权限", res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型目录返回 HTTP %d", res.StatusCode)
	}
	var page modelPage
	if err := readJSON(res, &page); err != nil {
		return nil, errors.New("模型目录格式无效或响应过大")
	}
	return page.ids(workspaceModelID, key.Value)
}

// WorkspaceCatalog uses the same page size and model IDs as the workspace daemon.
func WorkspaceCatalog(ctx context.Context, base string) ([]string, error) {
	return (APIKey{}).catalog(ctx, base, "models?limit=100", workspaceModelID)
}

var workspaceModelID = regexp.MustCompile(`^[!-~]{1,256}$`)

func (key APIKey) catalog(ctx context.Context, base, resource string, validID *regexp.Regexp) ([]string, error) {
	var page modelPage
	res, err := key.send(ctx, base, resource, nil, "application/json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if err := readJSON(res, &page); err != nil {
		return nil, err
	}
	return page.ids(validID, key.Value)
}

type modelPage struct {
	Data    []struct{ ID string }
	HasMore bool `json:"has_more"`
}

func (page modelPage) ids(validID *regexp.Regexp, secret string) ([]string, error) {
	if page.HasMore {
		return nil, errors.New("服务返回了分页模型目录，当前需要完整目录")
	}
	if len(page.Data) == 0 {
		return nil, errors.New("服务未返回可选模型")
	}
	ids := make([]string, 0, len(page.Data))
	seen := make(map[string]bool, len(page.Data))
	for _, item := range page.Data {
		if secret != "" && strings.Contains(item.ID, secret) {
			return nil, errors.New("模型目录包含敏感信息，已拒绝显示")
		}
		if !validID.MatchString(item.ID) || seen[item.ID] {
			return nil, errors.New("模型目录含无效或重复的 model ID")
		}
		seen[item.ID] = true
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// Chat sends a non-streaming conversation and joins the returned text blocks in order.
func Chat(ctx context.Context, base, model string, history []Message) (string, error) {
	payload, err := chatPayload(model, history, false)
	if err != nil {
		return "", err
	}
	var reply chatReply
	if err := request(ctx, base, "messages", payload, &reply); err != nil {
		return "", err
	}
	return reply.text()
}

func chatPayload(model string, history []Message, stream bool) ([]byte, error) {
	if !modelID.MatchString(model) || len(history) == 0 || len(history) > 1024 {
		return nil, errors.New("invalid model ID or conversation length")
	}
	type turn struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	turns := make([]turn, 0, len(history))
	remaining := maxBody
	for _, m := range history {
		if (m.Role != "user" && m.Role != "assistant") || len(m.Content) > remaining || !utf8.ValidString(m.Content) {
			return nil, errors.New("invalid or oversized chat message")
		}
		remaining -= len(m.Content)
		turns = append(turns, turn(m))
	}
	payload, err := json.Marshal(struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		Messages  []turn `json:"messages"`
		Stream    bool   `json:"stream,omitempty"`
	}{model, 1024, turns, stream})
	if err != nil || len(payload) > maxBody {
		return nil, errors.New("cannot encode chat within request size limit")
	}
	return payload, nil
}

type chatReply struct {
	Content []struct {
		Type string
		Text *string
	}
}

func (reply chatReply) text() (string, error) {
	var text strings.Builder
	found := false
	for _, block := range reply.Content {
		if block.Type == "text" {
			if block.Text == nil {
				return "", errors.New("missing text in response block")
			}
			text.WriteString(*block.Text)
			found = true
		}
	}
	if !found {
		return "", errors.New("local API returned no text blocks")
	}
	return text.String(), nil
}
