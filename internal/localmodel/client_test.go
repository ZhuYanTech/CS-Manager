package localmodel

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogReadOnly(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	for _, protocol := range []string{Anthropic, OpenAI} {
		t.Run(protocol, func(t *testing.T) {
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				version := ""
				if protocol == Anthropic {
					version = "2023-06-01"
				}
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" || r.Header.Get("anthropic-version") != version {
					t.Error("unexpected auth or API version headers")
				}
				if r.Method != "GET" || r.URL.RequestURI() != "/v1/models" || r.ContentLength != 0 {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				io.WriteString(w, `{"data":[{"id":"local/test:latest"},{"id":"other"},{"id":"other"}]}`)
			}))
			defer s.Close()
			ids, err := (APIKey{}).Catalog(t.Context(), s.URL+"/v1/", protocol)
			if err != nil || !slices.Equal(ids, []string{"local/test:latest", "other"}) || hits.Load() != 1 {
				t.Fatalf("Catalog = %v, %v (%d requests)", ids, err, hits.Load())
			}
		})
	}
}

func TestAddress(t *testing.T) {
	for base, want := range map[string]string{"localhost:3425/v1": "http://127.0.0.1:3425/v1", "https://[::1]:8443/v1": "https://[::1]:8443/v1", " http://localhost:80/ ": "http://127.0.0.1/v1"} {
		if got, err := BaseURL(base); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	for _, base := range []string{"http://127.0.0.1.example", "http://192.0.2.1", "http://[::]", "http://user@127.0.0.1", "ftp://127.0.0.1", "http://127.0.0.1?x", "http://127.0.0.1/#x", "http://127.0.0.1:65536", "http://127.0.0.1:0", "http://[::1%25lo0]", "http://127.0.0.1/other", "http://localhost:"} {
		if _, err := BaseURL(base); err == nil {
			t.Errorf("accepted %s", base)
		}
	}
}

func TestRefuseRedirect(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	if _, err := (APIKey{}).Catalog(t.Context(), s.URL, "unknown"); err == nil || hits.Load() != 0 {
		t.Fatal("unknown protocol reached upstream")
	}
	if _, err := (APIKey{}).Catalog(t.Context(), s.URL, OpenAI); err == nil || hits.Load() != 1 {
		t.Fatalf("redirect: hits=%d err=%v", hits.Load(), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (APIKey{}).Catalog(ctx, s.URL, Anthropic); err == nil || hits.Load() != 1 {
		t.Fatal("cancelled request reached upstream")
	}
}

func TestUpstreamFailures(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{429, `{"type":"error","error":{"message":"busy"}}`, "busy"},
		{200, `{"type":"error","error":{"message":"unloaded"}}`, "unloaded"},
		{502, "offline", "502"}, {200, strings.Repeat("x", maxBody+1), "1 MiB"},
		{200, `{"data":[{"id":"bad id"}]}`, "模型 ID"}, {200, `{} {}`, "目录"},
		{200, `{"data":[]}`, "目录"}, {200, `{"data":[{"id":"m"}],"has_more":true}`, "目录"},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		_, err := (APIKey{}).Catalog(t.Context(), s.URL, Anthropic)
		s.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %q in %v", tc.want, err)
		}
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
			ids, err := (APIKey{}).CustomCatalog(t.Context(), s.URL)
			if !slices.Equal(ids, tc.want) || (err != nil) != (tc.want == nil) {
				t.Fatalf("catalog = %v, %v; want %v", ids, err, tc.want)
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
	if err != nil || !slices.Equal(ids, []string{"fixture-model"}) {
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
