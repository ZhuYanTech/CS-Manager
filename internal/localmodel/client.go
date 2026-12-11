// Package localmodel talks to an Anthropic-compatible API on a literal loopback address.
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
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(base, "?#%") {
		return "", errors.New("invalid local API URL")
	}
	hostname := u.Hostname()
	if strings.EqualFold(hostname, "localhost") {
		hostname = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(hostname)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" {
		return "", errors.New("local API requires a literal loopback address")
	}
	host := ip.String()
	if ip.Is6() {
		host = "[" + host + "]"
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("invalid local API port")
		}
		host += ":" + p
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("empty local API port")
	}
	if ip.Is6() && !strings.HasPrefix(u.Host, "[") {
		return "", errors.New("IPv6 address must be bracketed")
	}
	switch strings.TrimSuffix(u.Path, "/") {
	case "", "/v1":
	default:
		return "", errors.New("local API base must be an origin or /v1")
	}
	return u.Scheme + "://" + host + "/v1/" + resource, nil
}

func send(ctx context.Context, base, resource string, payload []byte, accept string) (*http.Response, error) {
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
	return client.Do(req)
}

func request(ctx context.Context, base, resource string, payload []byte, result any) error {
	res, err := send(ctx, base, resource, payload, "application/json")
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
	var page struct {
		Data    []struct{ ID string }
		HasMore bool `json:"has_more"`
	}
	if err := request(ctx, base, "models", nil, &page); err != nil {
		return nil, err
	}
	if len(page.Data) == 0 || page.HasMore {
		return nil, errors.New("模型服务未返回完整的非空目录，可直接填写模型 ID")
	}
	ids := make([]string, 0, len(page.Data))
	for _, item := range page.Data {
		if !modelID.MatchString(item.ID) {
			return nil, errors.New("invalid model ID in catalog")
		}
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
