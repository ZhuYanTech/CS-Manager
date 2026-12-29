package localmodel

import (
	"errors"
	"net/http"
	"strings"
)

const (
	Bearer  = "Bearer"
	XAPIKey = "x-api-key"
)

// APIKey is supplied by one visible form, never loaded from the environment
// or included in connection preferences. Its zero value sends no credentials.
type APIKey struct {
	Value string `json:"-"`
	Mode  string
}

func (key APIKey) apply(req *http.Request) error {
	if key.Value == "" {
		return nil
	}
	if len(key.Value) > 4096 || strings.IndexFunc(key.Value, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return errors.New("API Key 格式无效，请检查空格、换行或长度")
	}
	switch key.Mode {
	case "", Bearer:
		req.Header.Set("Authorization", "Bearer "+key.Value)
	case XAPIKey:
		req.Header.Set("x-api-key", key.Value)
	default:
		return errors.New("请选择 API Key 认证方式")
	}
	return nil
}

// The default for new providers follows the selected protocol. Keep an
// explicit authentication override for gateways that use a different header.
func (key APIKey) headers(req *http.Request, protocol string, kind endpointKind) error {
	switch protocol {
	case Anthropic:
		req.Header.Set("anthropic-version", "2023-06-01")
		if kind == provider && key.Mode == "" {
			key.Mode = XAPIKey
		}
	case OpenAI:
	case Responses:
		if kind != provider {
			return errors.New("请选择接口协议。")
		}
	default:
		return errors.New("请选择接口协议。")
	}
	req.Header.Set("Accept", "application/json")
	return key.apply(req)
}
