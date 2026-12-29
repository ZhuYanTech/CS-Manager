package localmodel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProviderBaseURL(t *testing.T) {
	for raw, want := range map[string]string{
		" localhost:3425 ":                      "http://127.0.0.1:3425/v1",
		"http://[::1]:8080/v1/":                 "http://[::1]:8080/v1",
		"HTTPS://OPENROUTER.AI:443/api/v1":      "https://openrouter.ai/api/v1",
		"https://api.anthropic.com":             "https://api.anthropic.com/v1",
		"https://example.org/company_2/Team-A/": "https://example.org/company_2/Team-A/v1",
	} {
		got, err := ProviderBaseURL(raw)
		if err != nil || got != want {
			t.Errorf("%q: got %q %v", raw, got, err)
		}
		again, err := ProviderBaseURL(got)
		if err != nil || again != want {
			t.Errorf("not idempotent: %q %v", again, err)
		}
	}
	for _, bad := range []string{
		"", "https:///v1", "http://example.org", "http://localhost.invalid", "http://10.0.0.1",
		"https://a@b.example", "https://example.org:0", "https://example.org:65536",
		"https://example.org/v1?key=x", "https://example.org/v1#fragment", "https://example.org/a%2fb",
		"https://example.org/a/../b", "https://example.org/a//b", "https://example.org//", "https://example.org/a b",
		"https://example.org/api/v1/chat/completions/", "https://example.org/v1/responses",
		"https://example.org/messages", "https://example.org/models",
	} {
		if _, err := ProviderBaseURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []string{"https://example.org/v1", "localhost:1234/prefix/v1"} {
		if _, err := BaseURL(bad); err == nil {
			t.Errorf("legacy local path accepted %q", bad)
		}
	}
}

func TestProviderCatalog(t *testing.T) {
	const secret = "fixture-secret"
	for _, tc := range []struct{ proto, key, mode, auth, xapi string }{
		{OpenAI, "", "", "", ""},
		{Responses, secret, "", "Bearer " + secret, ""},
		{Anthropic, secret, "", "", secret},
		{Anthropic, secret, Bearer, "Bearer " + secret, ""},
		{OpenAI, secret, XAPIKey, "", secret},
	} {
		t.Run(tc.proto, func(t *testing.T) {
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/models" || r.ContentLength != 0 ||
					r.Header.Get("Authorization") != tc.auth || r.Header.Get("x-api-key") != tc.xapi ||
					(r.Header.Get("anthropic-version") != "") != (tc.proto == Anthropic) {
					t.Error("unexpected catalog request")
				}
				io.WriteString(w, `{"data":[{"id":"gateway/model"},{"id":"gateway/model"},{"id":"another"}]}`)
			}))
			defer s.Close()
			got, err := (APIKey{Value: tc.key, Mode: tc.mode}).ProviderCatalog(t.Context(), s.URL+"/api/v1/", tc.proto)
			if err != nil || hits.Load() != 1 || !slices.Equal(got, []string{"gateway/model", "another"}) {
				t.Fatal(got, err, hits.Load())
			}
		})
	}
}

const completedResponse = `{"status":"completed","output":[{"type":"reasoning","content":[{"type":"summary_text","text":"private"}]},{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"intermediate"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"text"}]}]}`

func TestMagpieCatalogAliases(t *testing.T) {
	const short = `{"id":"group/free","owned_by":"remote-magpie","magpie_label":"Free · Remote magpie"}`
	const full = `{"id":"remote-magpie/group/free","owned_by":"remote-magpie","magpie_label":"Free · Remote magpie"}`
	const other = `{"id":"other"}`
	const qualified = "remote-magpie/group/free"
	both := []string{"group/free", qualified}
	for _, tc := range []struct {
		name string
		kind endpointKind
		rows []string
		want []string
	}{
		{"short first", provider, []string{short, other, full}, []string{"other", qualified}},
		{"full first", provider, []string{full, other, short}, []string{qualified, "other"}},
		{"short only", provider, []string{short}, []string{"group/free"}},
		{"other label", provider, []string{short, strings.Replace(full, "Free", "Paid", 1)}, both},
		{"other owner", provider, []string{short, strings.Replace(full, `"owned_by":"remote-magpie"`, `"owned_by":"another"`, 1)}, both},
		{"missing label", provider, []string{short, `{"id":"remote-magpie/group/free","owned_by":"remote-magpie"}`}, both},
		{"ordinary", provider, []string{`{"id":"x","owned_by":"a"}`, `{"id":"a/x","owned_by":"a"}`}, []string{"x", "a/x"}},
		{"ambiguous", provider, []string{short, strings.Replace(short, "Free", "Paid", 1), full}, both},
		{"non-string metadata", provider, []string{short, `{"id":"remote-magpie/group/free","owned_by":{},"magpie_label":[]}`}, both},
		{"legacy", localOnly, []string{short, full}, both},
		{"workspace", workspaceCatalog, []string{short, full}, both},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				path := "/v1/models"
				if tc.kind == workspaceCatalog {
					path += "?limit=100"
				}
				if r.Method != http.MethodGet || r.URL.RequestURI() != path || r.ContentLength != 0 {
					t.Error("unexpected request")
				}
				io.WriteString(w, `{"data":[`+strings.Join(tc.rows, ",")+`]}`)
			}))
			defer s.Close()
			got, err := (APIKey{}).fetch(t.Context(), s.URL, OpenAI, tc.kind, client)
			if err != nil || hits.Load() != 1 || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, err %v, requests %d, want %v", got, err, hits.Load(), tc.want)
			}
		})
	}
}
