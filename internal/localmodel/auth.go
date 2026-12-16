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

// Never display service errors that could quote a credential back to the UI.
func (key APIKey) safeError(err error) error {
	if err == nil || key.Value == "" {
		return err
	}
	return errors.New("模型请求失败，请检查地址、认证方式和 API Key")
}
