// Package magpie discovers a running local Magpie gateway. Discovery never
// invokes a binary from PATH, starts Magpie, or reads provider credentials.
package magpie

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

const DefaultBase = "http://127.0.0.1:3425/v1"

type Gateway struct {
	Base, Version string
	Messages      bool
}

var (
	version = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][a-zA-Z0-9.-]+)?$`)
	client  = &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DisableCompression:     true,
			MaxResponseHeaderBytes: 32 << 10,
			IdleConnTimeout:        15 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

// Discover follows the address precedence documented by magpie status.
// Only use gateway.json's listen address as a hint, never its claimed identity.
func Discover(ctx context.Context) (Gateway, error) {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".config"))
	}
	if d, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, d)
	}
	addr := strings.TrimSpace(os.Getenv("MAGPIE_ADDR"))
	if addr == "" {
		for _, d := range dirs {
			if addr = statusAddress(filepath.Join(d, "magpie", "gateway.json")); addr != "" {
				break
			}
		}
	}
	if addr == "" {
		return Verify(ctx, DefaultBase)
	}
	return Verify(ctx, localListener(addr))
}

func statusAddress(path string) string {
	const limit = 16 << 10
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	var status struct {
		Addr       string
		HTTPS, TLS bool
	}
	if err != nil || len(b) > limit || json.Unmarshal(b, &status) != nil || status.Addr == "" {
		return ""
	}
	if (status.TLS || status.HTTPS) && !strings.Contains(status.Addr, "://") {
		return "https://" + localListener(status.Addr)
	}
	return status.Addr
}

// A wildcard listener on the local host is reachable through loopback. Never
// connect to a LAN address even when the gateway accepts other devices.
func localListener(addr string) string {
	if host, port, err := net.SplitHostPort(addr); err == nil {
		switch host {
		case "", "0.0.0.0":
			return net.JoinHostPort("127.0.0.1", port)
		case "::":
			return net.JoinHostPort("::1", port)
		}
	}
	return addr
}

// Verify checks the local gateway's public status endpoint, with no API Key.
// This is a protocol check, not a cryptographic proof of process identity.
func Verify(ctx context.Context, base string) (Gateway, error) {
	base, err := localmodel.BaseURL(strings.TrimSpace(base))
	if err != nil {
		return Gateway{}, errors.New("请输入本机 Magpie 网关地址，例如 http://127.0.0.1:3425/v1。")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "v1"), nil)
	if err != nil {
		return Gateway{}, errors.New("Magpie 网关地址无效。")
	}
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return Gateway{}, errors.New("无法连接本机 Magpie，请启动网关或检查端口。")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return Gateway{}, errors.New("网关要求身份验证，请在自定义 API 中填写地址和网关密钥。")
	}
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var status struct {
		Name, Version string
		APIs          []string
	}
	if err != nil || res.StatusCode != http.StatusOK || len(b) > limit || json.Unmarshal(b, &status) != nil ||
		!strings.EqualFold(status.Name, "magpie") || len(status.Version) > 64 || !version.MatchString(status.Version) ||
		!slices.Contains(status.APIs, "/v1/chat/completions") {
		return Gateway{}, errors.New("未识别到兼容的 Magpie 网关，请检查地址和版本。")
	}
	return Gateway{Base: base, Version: status.Version, Messages: slices.Contains(status.APIs, "/v1/messages")}, nil
}
