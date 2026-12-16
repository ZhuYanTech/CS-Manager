package localmodel

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAuthenticatedCatalogTLS(t *testing.T) {
	const secret = "synthetic-token-for-tests"
	for _, mode := range []string{Bearer, XAPIKey} {
		t.Run(mode, func(t *testing.T) {
			key := APIKey{Value: secret, Mode: mode}
			var hits atomic.Int32
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				if r.Method != "GET" || r.URL.RequestURI() != "/v1/models?limit=100" || r.ContentLength != 0 || r.Header.Get("Cookie") != "" || r.Header.Get("Proxy-Authorization") != "" {
					t.Error("unexpected catalog request")
				}
				bearer, api := r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
				if mode == Bearer && (bearer != "Bearer "+secret || api != "" || r.Header.Get("anthropic-version") != "") {
					t.Error("unexpected Bearer headers")
				}
				if mode == XAPIKey && (api != secret || bearer != "" || r.Header.Get("anthropic-version") != "2023-06-01") {
					t.Error("unexpected Messages headers")
				}
				switch n {
				case 1:
					io.WriteString(w, `{"data":[{"id":"m"}]}`)
				case 2:
					w.WriteHeader(401)
					io.WriteString(w, `{"error":{"message":"`+secret+`"}}`)
				case 3:
					io.WriteString(w, `{"data":[{"id":"`+secret+`"}]}`)
				case 4:
					http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
				default:
					t.Error("unexpected request")
				}
			}))
			defer s.Close()
			transport := s.Client().Transport.(*http.Transport).Clone()
			defer transport.CloseIdleConnections()
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
			}
			h := &http.Client{Transport: transport, CheckRedirect: client.CheckRedirect}
			base := "https://" + s.Certificate().DNSNames[0] + "/v1"
			ids, err := key.customCatalog(t.Context(), base, h)
			if err != nil || len(ids) != 1 || ids[0] != "m" {
				t.Fatal("authenticated catalog did not return expected model")
			}
			for _, status := range []string{"401", "敏感信息", "307"} {
				_, err := key.customCatalog(t.Context(), base, h)
				if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), status) {
					t.Errorf("unexpected error for %s", status)
				}
			}
			for _, bad := range []string{"http://remote.example", "https://user:password@example.org", "https://wrong.invalid", "https://example.org?token=x"} {
				if _, err := key.customCatalog(t.Context(), bad, h); err == nil {
					t.Error("bad endpoint accepted")
				}
			}
			for _, bad := range []string{"a\nb", "bad key", strings.Repeat("a", 4097)} {
				if _, err := (APIKey{Value: bad}).customCatalog(t.Context(), base, h); err == nil {
					t.Error("bad key accepted")
				}
			}
			if hits.Load() != 4 {
				t.Error("credential sent to unexpected endpoint")
			}
			data, err := json.Marshal(key)
			if err != nil || strings.Contains(string(data), secret) {
				t.Error("serializable API key")
			}
		})
	}
}

func TestManualDiagnosticAuth(t *testing.T) {
	const secret = "test-session-credential"
	for _, mode := range []string{Bearer, XAPIKey} {
		t.Run(mode, func(t *testing.T) {
			key := APIKey{Value: secret, Mode: mode}
			catalog, send, path := key.Catalog, key.StreamChat, "/v1/messages"
			if mode == Bearer {
				catalog, send, path = key.OpenAICatalog, key.OpenAIStreamChat, "/v1/chat/completions"
			}
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				if mode == Bearer && (r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("X-Api-Key") != "") {
					t.Error("missing or mixed bearer authentication")
				}
				if mode == XAPIKey && (r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != secret) {
					t.Error("missing or mixed x-api-key authentication")
				}
				switch n {
				case 1:
					if r.Method != "GET" || r.URL.RequestURI() != "/v1/models" {
						t.Error("bad diagnostic catalog request")
					}
					io.WriteString(w, `{"data":[{"id":"test-id"}]}`)
				case 2:
					if r.Method != "POST" || r.URL.RequestURI() != path {
						t.Error("bad manual chat request")
					}
					raw, _ := io.ReadAll(r.Body)
					if strings.Contains(string(raw), secret) {
						t.Error("key in body")
					}
					w.WriteHeader(403)
					io.WriteString(w, `{"error":{"message":"`+secret+`"}}`)
				default:
					t.Error("unexpected request")
				}
			}))
			defer s.Close()
			ids, err := catalog(t.Context(), s.URL)
			if err != nil || len(ids) != 1 || hits.Load() != 1 {
				t.Fatal("expected only catalog response")
			}
			if _, err := send(t.Context(), s.URL, ids[0], []Message{{Role: "user", Content: "test"}}, nil); err == nil || strings.Contains(err.Error(), secret) || hits.Load() != 2 {
				t.Error("expected redacted diagnostic failure")
			}
		})
	}
}
