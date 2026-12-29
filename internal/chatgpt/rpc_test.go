package chatgpt

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const (
	hello = `{"id":1,"result":{"userAgent":"codex-test"}}`
	login = `{"id":2,"result":{"account":{"type":"chatgpt","planType":"pro"}}}`
)

func rpcFixture(t *testing.T, replies ...string) (*server, *bytes.Buffer) {
	t.Helper()
	var wire bytes.Buffer
	s, err := connect(strings.NewReader(hello+"\n"+strings.Join(replies, "\n")), &wire)
	if err != nil {
		t.Fatal(err)
	}
	return s, &wire
}

func requests(t *testing.T, wire *bytes.Buffer, methods ...string) []map[string]any {
	t.Helper()
	var params []map[string]any
	dec := json.NewDecoder(wire)
	for _, method := range methods {
		var r struct {
			Method string
			Params map[string]any
		}
		if err := dec.Decode(&r); err != nil || r.Method != method {
			t.Fatalf("want %s, got %s (%v)", method, r.Method, err)
		}
		params = append(params, r.Params)
	}
	if dec.More() {
		t.Fatal("unexpected additional request")
	}
	return params
}

func TestRPCReadOnlyDiscovery(t *testing.T) {
	s, wire := rpcFixture(t,
		`{"id":2,"result":{"account":{"type":"chatgpt","planType":"pro","email":"private@example.org"}}}`,
		`{"method":"account/updated","params":{"authMode":"chatgpt"}}`,
		`{"id":3,"result":{"data":[{"id":"gpt-test"}]}}`,
		`{"id":4,"error":{"message":"private quota details"}}`)
	catalog, err := readCatalog(s)
	if err != nil || len(catalog.Models) != 1 || strings.Contains(wire.String(), "private") {
		t.Fatalf("discovery failed: %v", err)
	}
	requests(t, wire, "initialize", "initialized", "account/read", "model/list", "account/rateLimits/read")
}

func TestRPCFailedDiscoveryStopsAtCatalog(t *testing.T) {
	for _, response := range []string{
		`{"id":3,"result":{"data":[]}}`,
		`{"id":3,"error":{"message":"private server details"}}`,
	} {
		s, wire := rpcFixture(t, login, response)
		if got, err := readCatalog(s); err == nil || len(got.Models) != 0 || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid discovery result or unsafe error: %v", err)
		}
		requests(t, wire, "initialize", "initialized", "account/read", "model/list")
	}
}

func TestRPCRejectsNonCatalogOperations(t *testing.T) {
	s, wire := rpcFixture(t)
	for _, bad := range []struct {
		method string
		params any
	}{
		{"account/logout", nil},
		{"unknown", nil},
		{"account/read", nil},
		{"account/read", map[string]bool{"refreshToken": true}},
		{"account/read", map[string]bool{"refreshToken": false, "extra": true}},
	} {
		if err := s.call(bad.method, bad.params, &struct{}{}); !errors.Is(err, errProtocol) {
			t.Fatal("unexpected result for", bad.method, err)
		}
	}
	requests(t, wire, "initialize", "initialized")
}

func TestRPCQuotaDoesNotGateDiscovery(t *testing.T) {
	s, wire := rpcFixture(t, login,
		`{"id":3,"result":{"data":[{"id":"gpt-test"}]}}`,
		`{"id":4,"result":{"rateLimits":{"primary":{"windowDurationMins":300,"usedPercent":100}}}}`)
	catalog, err := readCatalog(s)
	if err != nil || len(catalog.Models) != 1 || !reflect.DeepEqual(catalog.Limits, []Limit{{Minutes: 300, UsedPercent: 100}}) {
		t.Fatal("catalog missing despite successful lookup", err)
	}
	params := requests(t, wire, "initialize", "initialized", "account/read", "model/list", "account/rateLimits/read")
	if !reflect.DeepEqual(params[2], map[string]any{"refreshToken": false}) || len(params[4]) != 0 {
		t.Fatal("unexpected discovery parameters")
	}
}

func TestRPCRejectsMalformedAndServerInitiatedRequests(t *testing.T) {
	for _, response := range []string{
		`{"id":4,"result":{"account":{"type":"chatgpt"}}}`,
		`{"id":2,"method":"requestApproval","params":{"command":"private"}}`,
		`{"private"`,
		`{}`,
		"",
	} {
		s, wire := rpcFixture(t, response)
		if got, err := readCatalog(s); err == nil || len(got.Models) != 0 || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid result accepted or exposed: %v", err)
		}
		requests(t, wire, "initialize", "initialized", "account/read")
	}
}
