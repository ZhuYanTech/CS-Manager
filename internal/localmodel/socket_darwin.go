package localmodel

import (
	"context"
	"net"
	"net/http"
)

// SocketCatalog uses the same parser and model ID limits as the direct
// loopback route. Do not fall back to TCP if Manager has exited.
func SocketCatalog(ctx context.Context, socket string) ([]string, error) {
	t := client.Transport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}
	defer t.CloseIdleConnections()
	h := &http.Client{Transport: t, Timeout: client.Timeout, CheckRedirect: client.CheckRedirect}
	return (APIKey{}).customCatalog(ctx, "http://127.0.0.1", h)
}
