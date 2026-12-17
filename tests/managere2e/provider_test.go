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
	modelA       = "test-local-model"
	modelB       = "test-local-model-alt"
	catalogRoute = "GET /v1/models?limit=100"
	messageRoute = "POST /v1/messages"
	countRoute   = "POST /v1/messages/count_tokens"
)

// Retain only known route names, authentication modes and synthetic model IDs.
// In particular, an unexpected URL can itself contain a credential.
type requestRecord struct {
	route, auth, model string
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
	case catalogRoute:
		n := p.record(requestRecord{route: route, auth: mode})
		if mode == "invalid" || (mode == "anonymous" && p.secret != "" && n != 1) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"id":%q,"display_name":"Synthetic GUI test A"},{"id":%q,"display_name":"Synthetic GUI test B"}],"has_more":false}`, modelA, modelB)
	case messageRoute, countRoute:
		if r.ContentLength < 0 || r.ContentLength > 2<<20 {
			p.record(requestRecord{route: "rejected"})
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		var req struct{ Model string }
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil || json.Unmarshal(body, &req) != nil || (req.Model != modelA && req.Model != modelB) {
			p.record(requestRecord{route: "rejected"})
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		p.record(requestRecord{route, mode, req.Model})
		if route == countRoute {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"input_tokens":1}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeReply(w, req.Model)
	default:
		p.record(requestRecord{route: "unexpected"})
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeReply(w io.Writer, model string) {
	text := "CS_MANAGER_REPLY_A"
	if model == modelB {
		text = "CS_MANAGER_REPLY_B"
	}
	for _, event := range []map[string]any{
		{"type": "message_start", "message": map[string]any{
			"id": "msg_manager_synthetic", "type": "message", "role": "assistant", "model": model,
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]int{"input_tokens": 1, "output_tokens": 0},
		}},
		{"type": "content_block_start", "index": 0, "content_block": map[string]string{"type": "text", "text": ""}},
		{"type": "content_block_delta", "index": 0, "delta": map[string]string{"type": "text_delta", "text": text}},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]int{"output_tokens": 4}},
		{"type": "message_stop"},
	} {
		data, _ := json.Marshal(event)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
	}
}

func request(t *testing.T, p *provider, route, body string, headers http.Header, status int) string {
	t.Helper()
	method, path, _ := strings.Cut(route, " ")
	req, err := http.NewRequestWithContext(t.Context(), method, p.URL+path, strings.NewReader(body))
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
	if status == http.StatusOK {
		kind := "application/json"
		if route == messageRoute {
			kind = "text/event-stream"
		}
		if res.Header.Get("Content-Type") != kind {
			t.Fatalf("expected %s", kind)
		}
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
	data := request(t, p, catalogRoute, "", nil, 200)
	if json.Unmarshal([]byte(data), &catalog) != nil || catalog.More || len(catalog.Data) != 2 {
		t.Fatal("expected two synthetic models")
	}
	for i, model := range []string{modelA, modelB} {
		suffix := []string{"A", "B"}[i]
		if catalog.Data[i].ID != model || catalog.Data[i].Name != "Synthetic GUI test "+suffix {
			t.Error("incorrect model catalog")
		}
		body := fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"private text"}]}`, model)
		if request(t, p, countRoute, body, nil, 200) != `{"input_tokens":1}` {
			t.Error("unexpected token count")
		}
		stream := request(t, p, messageRoute, body, nil, 200)
		var events []string
		for _, frame := range strings.Split(strings.TrimSuffix(stream, "\n\n"), "\n\n") {
			name, payload, _ := strings.Cut(frame, "\ndata: ")
			var event struct {
				Type    string
				Message struct{ Model string }
				Delta   struct{ Text string }
			}
			if json.Unmarshal([]byte(payload), &event) != nil || name != "event: "+event.Type {
				t.Fatal("invalid SSE frame")
			}
			if (event.Type == "message_start" && event.Message.Model != model) ||
				(event.Type == "content_block_delta" && event.Delta.Text != "CS_MANAGER_REPLY_"+suffix) {
				t.Error("incorrect model routing")
			}
			events = append(events, event.Type)
		}
		if !slices.Equal(events, []string{"message_start", "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop"}) {
			t.Error("incomplete Messages stream")
		}
	}
	request(t, p, messageRoute, `{"model":"unlisted"}`, nil, 400)
	request(t, p, countRoute, `{}`, nil, 400)
	request(t, p, messageRoute, `{"model":"test-local-model"} {}`, nil, 400)
	request(t, p, messageRoute, strings.Repeat("x", (2<<20)+1), nil, 413)
	request(t, p, "GET /v1/models?key=private", "", nil, 404)
	want := []requestRecord{
		{catalogRoute, "anonymous", ""}, {countRoute, "anonymous", modelA}, {messageRoute, "anonymous", modelA},
		{countRoute, "anonymous", modelB}, {messageRoute, "anonymous", modelB},
		{route: "rejected"}, {route: "rejected"}, {route: "rejected"}, {route: "rejected"}, {route: "unexpected"},
	}
	if !slices.Equal(p.records(), want) {
		t.Error("routing audit must contain only known metadata")
	}
}

func TestSyntheticCatalogAuth(t *testing.T) {
	p := startProvider(t, true)
	request(t, p, catalogRoute, "", nil, 200)
	request(t, p, catalogRoute, "", http.Header{"Authorization": {"Bearer invalid"}}, 401)
	request(t, p, catalogRoute, "", http.Header{"Authorization": {"Bearer " + p.secret}}, 200)
	request(t, p, catalogRoute, "", http.Header{"X-Api-Key": {p.secret}}, 200)
	request(t, p, catalogRoute, "", nil, 401)
	request(t, p, catalogRoute, "", http.Header{"Authorization": {"Bearer " + p.secret}, "X-Api-Key": {p.secret}}, 401)
	request(t, p, catalogRoute, "", http.Header{"X-Api-Key": {p.secret, p.secret}}, 401)
	var want []requestRecord
	for _, mode := range []string{"anonymous", "invalid", "bearer", "x-api-key", "anonymous", "invalid", "invalid"} {
		want = append(want, requestRecord{catalogRoute, mode, ""})
	}
	if !slices.Equal(p.records(), want) {
		t.Error("unexpected authorization sequence")
	}
}
