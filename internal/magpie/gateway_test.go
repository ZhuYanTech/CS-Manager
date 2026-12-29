package magpie

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

const gatewayStatus = `{"name":"magpie","version":"0.1.7941","apis":["/v1/chat/completions","/v1/responses"]}`

func TestDiscoverLocalGateway(t *testing.T) {
	var checks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checks.Add(1)
		if r.Method != http.MethodGet || r.RequestURI != "/" || r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" || r.Header.Get("Cookie") != "" {
			t.Error("discovery should only read the public status endpoint")
		}
		io.WriteString(w, gatewayStatus)
	}))
	defer server.Close()
	t.Setenv("MAGPIE_ADDR", "")
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("USERPROFILE", d)
	dir := filepath.Join(d, ".config", "magpie")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	addr := server.Listener.Addr().String()
	status := fmt.Sprintf(`{"addr":%q,"version":"stale"}`, strings.Replace(addr, "127.0.0.1", "0.0.0.0", 1))
	if err := os.WriteFile(filepath.Join(dir, "gateway.json"), []byte(status), 0600); err != nil {
		t.Fatal(err)
	}
	want := Gateway{Base: server.URL + "/v1", Version: "0.1.7941"}
	got, err := Discover(t.Context())
	if err != nil || got != want {
		t.Fatalf("discovery %v %v", got, err)
	}
	t.Setenv("MAGPIE_ADDR", "https://example.invalid:3425")
	if _, err = Discover(t.Context()); err == nil {
		t.Error("unsafe override accepted")
	}
	got, err = Verify(t.Context(), strings.Replace(server.URL, "127.0.0.1", "localhost", 1)+"/v1/")
	if err != nil || got != want {
		t.Fatalf("manual verification %v %v", got, err)
	}
	if checks.Load() != 2 {
		t.Fatal("unexpected network request")
	}
}

func TestVerifyRejectsImpostors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusOK, `{"object":"list","data":[]}`},
		{http.StatusOK, strings.Replace(gatewayStatus, "magpie", "something-else", 1)},
		{http.StatusOK, strings.Replace(gatewayStatus, "chat/completions", "models", 1)},
		{http.StatusOK, strings.Replace(gatewayStatus, "0.1.7941", "private text", 1)},
		{http.StatusOK, gatewayStatus + strings.Repeat(" ", 64<<10)},
		{http.StatusUnauthorized, "private text"},
		{http.StatusForbidden, "private text"},
		{http.StatusFound, gatewayStatus},
	} {
		var redirected atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				redirected.Store(true)
			}
			w.Header().Set("Location", "/other")
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		got, err := Verify(t.Context(), server.URL)
		server.Close()
		if err == nil || got != (Gateway{}) || strings.Contains(err.Error(), "private") || redirected.Load() {
			t.Fatal(got, err)
		}
	}
}

func TestVerifyLocalOnly(t *testing.T) {
	for _, bad := range []string{"", "https://example.com", "http://0.0.0.0:3425", "https://192.168.0.7", "http://[fd00::1]:3425", "http://localhost:3425/v1/models", "https://private@localhost:3425", "http://localhost:3425?key=private"} {
		if _, err := Verify(t.Context(), bad); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("address %s gave %v", bad, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Verify(ctx, DefaultBase); err == nil {
		t.Fatal("canceled verification accepted")
	}
}

func TestInstalledGateway(t *testing.T) {
	if os.Getenv("CS_TEST_MAGPIE_CATALOG") != "1" {
		t.Skip("requires a running local Magpie gateway")
	}
	g, err := Discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids, err := (localmodel.APIKey{}).ProviderCatalog(t.Context(), g.Base, localmodel.OpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) == 0 {
		t.Fatal("empty gateway catalog")
	}
	t.Logf("verified Magpie %s, %d models", g.Version, len(ids))
}
