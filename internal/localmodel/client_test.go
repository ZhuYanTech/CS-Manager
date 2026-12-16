package localmodel

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestConversation(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Error("unexpected auth or API version headers")
		}
		switch r.URL.Path {
		case "/v1/models":
			if r.Method != "GET" {
				t.Errorf("models method = %s", r.Method)
			}
			io.WriteString(w, `{"data":[{"id":"local/test:latest"}]}`)
		case "/v1/messages":
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
				t.Error("invalid message request")
			}
			var req struct {
				Model     string
				MaxTokens int `json:"max_tokens"`
				Messages  []map[string]string
			}
			want := []map[string]string{{"role": "user", "content": "hello"}, {"role": "assistant", "content": "hi"}, {"role": "user", "content": "again"}}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "local/test:latest" || req.MaxTokens <= 0 || !reflect.DeepEqual(req.Messages, want) {
				t.Errorf("invalid payload: %+v, %v", req, err)
			}
			io.WriteString(w, `{"type":"message","content":[{"type":"thinking"},{"type":"text","text":"hello "},{"type":"text","text":"again"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer s.Close()
	ids, err := Catalog(context.Background(), s.URL+"/v1/")
	if err != nil || !reflect.DeepEqual(ids, []string{"local/test:latest"}) {
		t.Fatalf("Catalog = %v, %v", ids, err)
	}
	text, err := Chat(context.Background(), s.URL, ids[0], []Message{{"user", "hello"}, {"assistant", "hi"}, {"user", "again"}})
	if err != nil || text != "hello again" {
		t.Fatalf("Chat = %q, %v", text, err)
	}
}

func TestWorkspaceCatalogMatchesDaemon(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"model ID", `{"data":[{"id":"@local/model"}]}`, []string{"@local/model"}},
		{"duplicate", `{"data":[{"id":"model"},{"id":"model"}]}`, nil},
		{"pagination", `{"data":[{"id":"model"}],"has_more":true}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/v1/models?limit=100" {
					t.Errorf("unexpected catalog request: %s", r.URL.RequestURI())
				}
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			for _, catalog := range []func(context.Context, string) ([]string, error){WorkspaceCatalog, CustomCatalog} {
				ids, err := catalog(t.Context(), s.URL)
				if !reflect.DeepEqual(ids, tc.want) || (err == nil) != (tc.want != nil) {
					t.Fatalf("catalog = %v, %v; want %v", ids, err, tc.want)
				}
			}
		})
	}
}

func TestCustomCatalogRemoteTLS(t *testing.T) {
	var hits atomic.Int32
	var redirect atomic.Bool
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/v1/models?limit=100" || r.ContentLength != 0 {
			t.Error("discovery sent a request other than a catalog GET")
		}
		for _, h := range []string{"Authorization", "X-Api-Key", "Cookie", "Proxy-Authorization"} {
			if r.Header.Get(h) != "" {
				t.Error("unexpected credential header")
			}
		}
		if redirect.Load() {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		io.WriteString(w, `{"data":[{"id":"fixture-model"}]}`)
	}))
	defer s.Close()
	// Test the certificate's real DNS SAN with only the TCP connection routed to the fixture.
	host := s.Certificate().DNSNames[0]
	transport := s.Client().Transport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	h := &http.Client{Transport: transport, CheckRedirect: client.CheckRedirect}
	base := "https://" + host
	ids, err := (APIKey{}).customCatalog(t.Context(), base, h)
	if err != nil || !reflect.DeepEqual(ids, []string{"fixture-model"}) {
		t.Fatalf("catalog = %v, %v", ids, err)
	}
	redirect.Store(true)
	if _, err := (APIKey{}).customCatalog(t.Context(), base, h); err == nil || hits.Load() != 2 {
		t.Fatal("redirect followed or accepted")
	}
	if _, err := (APIKey{}).customCatalog(t.Context(), "https://wrong.invalid", h); err == nil || hits.Load() != 2 {
		t.Fatal("accepted mismatched certificate")
	}
	for _, base := range []string{"http://example.test", "https://user@example.test", "https://[example.test]", "https://example.test?x", "https://example.test/#x", "https://example.test:0"} {
		if _, err := (APIKey{}).customCatalog(t.Context(), base, h); err == nil || hits.Load() != 2 {
			t.Fatal("invalid address reached provider")
		}
	}
}

func TestAddress(t *testing.T) {
	if got, err := endpoint("localhost:3425/v1", "models"); err != nil || got != "http://127.0.0.1:3425/v1/models" {
		t.Fatal(got, err)
	}
	for _, base := range []string{"http://127.0.0.1.example", "http://192.0.2.1", "http://[::]", "http://user@127.0.0.1", "ftp://127.0.0.1", "http://127.0.0.1?x", "http://127.0.0.1/#x", "http://127.0.0.1:65536", "http://127.0.0.1:0", "http://[::1%25lo0]", "http://127.0.0.1/other"} {
		if _, err := endpoint(base, "models"); err == nil {
			t.Errorf("accepted %s", base)
		}
	}
	if got, err := endpoint("https://[::1]:8443/v1", "messages"); err != nil || got != "https://[::1]:8443/v1/messages" {
		t.Errorf("IPv6 endpoint = %q, %v", got, err)
	}
}

func TestRequestLimitsAndRedirect(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/v1/messages" {
			http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
		}
	}))
	defer s.Close()
	for _, tc := range []struct{ model, role, content string }{
		{"bad id", "user", "hi"}, {"m", "system", "hi"}, {"m", "user", strings.Repeat("x", maxBody+1)}, {"m", "user", strings.Repeat("\x00", maxBody/6+1)},
	} {
		if _, err := Chat(context.Background(), s.URL, tc.model, []Message{{tc.role, tc.content}}); err == nil {
			t.Error("accepted invalid request")
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid request reached upstream")
	}
	if _, err := Chat(context.Background(), s.URL, "m", []Message{{"user", "hi"}}); err == nil || hits.Load() != 1 {
		t.Fatalf("redirect: hits=%d err=%v", hits.Load(), err)
	}
}

func TestUpstreamFailures(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{429, `{"type":"error","error":{"message":"busy"}}`, "busy"}, {200, `{"type":"error","error":{"message":"unloaded"}}`, "unloaded"}, {502, "offline", "502"}, {200, strings.Repeat("x", maxBody+1), "size limit"}, {200, `{"data":[{"id":"bad id"}]}`, "model ID"}, {200, `{} {}`, "invalid character"},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		_, err := Catalog(context.Background(), s.URL)
		s.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q in %v", tc.want, err)
		}
	}
}
