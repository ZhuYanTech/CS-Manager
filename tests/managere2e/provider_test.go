package managere2e

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	modelA        = "test-local-model"
	modelB        = "test-local-model-alt"
	catalogRoute  = "GET /v1/models?limit=100"
	providerRoute = "GET /v1/models"
)

// Retain only the known catalog route and authentication mode.
// In particular, an unexpected URL can itself contain a credential.
type requestRecord struct {
	route, auth string
}

type provider struct {
	*httptest.Server
	secret   string
	mu       sync.Mutex
	requests []requestRecord
}

func startProvider(t *testing.T, authenticate bool) *provider {
	t.Helper()
	p := &provider{}
	if authenticate {
		p.secret = "fixture-" + rand.Text()
	}
	p.Server = httptest.NewUnstartedServer(p)
	p.Config.ErrorLog = log.New(io.Discard, "", 0)
	p.Config.ReadTimeout = 5 * time.Second
	p.Start()
	t.Cleanup(p.Close)
	if !strings.HasPrefix(p.URL, "http://127.0.0.1:") {
		t.Fatal("synthetic provider requires IPv4 loopback")
	}
	return p
}

func (p *provider) records() []requestRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requests)
}

func (p *provider) record(entry requestRecord) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, entry)
	return len(p.requests)
}

func (p *provider) authMode(h http.Header) string {
	bearer, key := h.Values("Authorization"), h.Values("X-Api-Key")
	switch {
	case len(bearer) == 0 && len(key) == 0:
		return "anonymous"
	case p.secret != "" && len(bearer) == 1 && bearer[0] == "Bearer "+p.secret && len(key) == 0:
		return "bearer"
	case p.secret != "" && len(key) == 1 && key[0] == p.secret && len(bearer) == 0:
		return "x-api-key"
	default:
		return "invalid"
	}
}

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	route := r.Method + " " + r.RequestURI
	mode := p.authMode(r.Header)
	switch route {
	case catalogRoute, providerRoute:
		n := p.record(requestRecord{route: route, auth: mode})
		if mode == "invalid" || (mode == "anonymous" && p.secret != "" && n != 1) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"id":%q,"display_name":"Synthetic GUI test A"},{"id":%q,"display_name":"Synthetic GUI test B"}],"has_more":false}`, modelA, modelB)
	default:
		p.record(requestRecord{route: "unexpected"})
		w.WriteHeader(http.StatusNotFound)
	}
}

func request(t *testing.T, p *provider, route string, headers http.Header, status int) string {
	t.Helper()
	path := strings.TrimPrefix(route, "GET ")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, p.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = headers
	res, err := p.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("synthetic API returned HTTP %d, want %d (read error %v)", res.StatusCode, status, err)
	}
	if status == http.StatusOK && res.Header.Get("Content-Type") != "application/json" {
		t.Fatal("expected application/json")
	}
	return string(data)
}

func TestSyntheticModels(t *testing.T) {
	p := startProvider(t, false)
	var catalog struct {
		Data []struct {
			ID   string
			Name string `json:"display_name"`
		}
		More bool `json:"has_more"`
	}
	data := request(t, p, catalogRoute, nil, 200)
	if json.Unmarshal([]byte(data), &catalog) != nil || catalog.More || len(catalog.Data) != 2 {
		t.Fatal("expected two synthetic models")
	}
	for i, model := range []string{modelA, modelB} {
		suffix := []string{"A", "B"}[i]
		if catalog.Data[i].ID != model || catalog.Data[i].Name != "Synthetic GUI test "+suffix {
			t.Error("incorrect model catalog")
		}
	}
	request(t, p, "GET /v1/models?key=private", nil, 404)
	want := []requestRecord{{catalogRoute, "anonymous"}, {route: "unexpected"}}
	if !slices.Equal(p.records(), want) {
		t.Error("routing audit must contain only known metadata")
	}
}

func TestSyntheticCatalogAuth(t *testing.T) {
	p := startProvider(t, true)
	request(t, p, catalogRoute, nil, 200)
	request(t, p, catalogRoute, http.Header{"Authorization": {"Bearer invalid"}}, 401)
	request(t, p, catalogRoute, http.Header{"Authorization": {"Bearer " + p.secret}}, 200)
	request(t, p, catalogRoute, http.Header{"X-Api-Key": {p.secret}}, 200)
	request(t, p, catalogRoute, nil, 401)
	request(t, p, catalogRoute, http.Header{"Authorization": {"Bearer " + p.secret}, "X-Api-Key": {p.secret}}, 401)
	request(t, p, catalogRoute, http.Header{"X-Api-Key": {p.secret, p.secret}}, 401)
	var want []requestRecord
	for _, mode := range []string{"anonymous", "invalid", "bearer", "x-api-key", "anonymous", "invalid", "invalid"} {
		want = append(want, requestRecord{catalogRoute, mode})
	}
	if !slices.Equal(p.records(), want) {
		t.Error("unexpected authorization sequence")
	}
}
