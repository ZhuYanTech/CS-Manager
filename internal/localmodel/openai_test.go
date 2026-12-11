package localmodel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// openAITestChunk renders one OpenAI-compatible SSE chunk that carries text on
// the first choice.
func openAITestChunk(content string) string {
	payload, err := json.Marshal(map[string]any{
		"object": "chat.completion.chunk",
		"choices": []map[string]any{{
			"index": 0,
			"delta": map[string]string{"role": "assistant", "content": content},
		}},
	})
	if err != nil {
		panic(err)
	}
	return "data: " + string(payload) + "\n\n"
}

// openAITestLimit reports whether err mentions a size bound.
func openAITestLimit(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, want := range []string{"limit", "exceed", "too large", "too long"} {
		if strings.Contains(msg, want) {
			return true
		}
	}
	return false
}

func TestOpenAIStreamChatSSEIncremental(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	first := make(chan struct{})
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("content type = %q", ct)
		}
		if auth := r.Header.Get("Authorization"); auth != "" {
			t.Errorf("unexpected credential header %q", auth)
		}
		if key := r.Header.Get("X-Api-Key"); key != "" {
			t.Errorf("unexpected credential header %q", key)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
		var body struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		want := []Message{{"user", "hello"}, {"assistant", "hi"}, {"user", "again"}}
		got := make([]Message, 0, len(body.Messages))
		for _, m := range body.Messages {
			got = append(got, Message{m.Role, m.Content})
		}
		if body.Model != "local/test:latest" || !body.Stream || !reflect.DeepEqual(got, want) {
			t.Errorf("payload = %+v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		// Only choice index 0 may reach the callback.
		io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"one\"}},{\"index\":1,\"delta\":{\"content\":\"second-choice\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-first:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, openAITestChunk("two")+"data: [DONE]\n\n")
		w.(http.Flusher).Flush()
		// Hold the connection open: the client must return once [DONE] is
		// dispatched, without waiting for the body to end.
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer s.Close()
	var chunks []string
	text, err := OpenAIStreamChat(ctx, s.URL, "local/test:latest", []Message{{"user", "hello"}, {"assistant", "hi"}, {"user", "again"}}, func(chunk string) {
		chunks = append(chunks, chunk)
		if len(chunks) == 1 {
			close(first)
		}
	})
	if err != nil {
		t.Fatalf("OpenAIStreamChat: %v", err)
	}
	if text != "onetwo" {
		t.Errorf("text = %q", text)
	}
	if !reflect.DeepEqual(chunks, []string{"one", "two"}) {
		t.Errorf("callbacks = %q", chunks)
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want 1", hits.Load())
	}
}

func TestOpenAIStreamChatJSONFallback(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hello world"},"finish_reason":"stop"}]}`)
	}))
	defer s.Close()
	var chunks []string
	text, err := OpenAIStreamChat(context.Background(), s.URL, "m", []Message{{"user", "hi"}}, func(chunk string) {
		chunks = append(chunks, chunk)
	})
	if err != nil || text != "hello world" {
		t.Fatalf("text = %q, err = %v", text, err)
	}
	if !reflect.DeepEqual(chunks, []string{"hello world"}) {
		t.Errorf("callbacks = %q", chunks)
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want 1", hits.Load())
	}
}

func TestOpenAIStreamChatTruncation(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"empty", ""},
		{"no done marker", openAITestChunk("partial")},
		{"finish reason without done", openAITestChunk("partial") + "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"},
		{"done marker without terminator", openAITestChunk("partial") + "data: [DONE]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			text, err := OpenAIStreamChat(ctx, s.URL, "m", []Message{{"user", "hi"}}, nil)
			if err == nil {
				t.Fatalf("truncated stream reported success, text = %q", text)
			}
		})
	}
}

func TestOpenAIStreamChatErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, want, ctype string
		status                  int
	}{
		{"http status", "", "503", "text/event-stream", 503},
		{"http error body", `{"error":{"message":"busy"}}`, "busy", "application/json", 429},
		{"malformed chunk", "data: {oops\n\n", "", "text/event-stream", 200},
		{"stream error object", "data: {\"error\":{\"message\":\"overloaded\"}}\n\n", "overloaded", "text/event-stream", 200},
		{"named stream error", "event: error\ndata: offline\n\n", "offline", "text/event-stream", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.ctype)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			_, err := OpenAIStreamChat(ctx, s.URL, "m", []Message{{"user", "hi"}}, nil)
			if err == nil {
				t.Fatal("expected an error")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q in %v", tc.want, err)
			}
		})
	}
}

func TestOpenAIStreamChatCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, openAITestChunk("first"))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	defer s.Close()
	_, err := OpenAIStreamChat(ctx, s.URL, "m", []Message{{"user", "hi"}}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestOpenAIStreamChatSizeLimits(t *testing.T) {
	comment := ":" + strings.Repeat("x", 1021) + "\n\n"
	oversized := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"" + strings.Repeat("y", maxEvent+16) + "\"}}]}\n\n"
	for _, tc := range []struct{ name, body string }{
		{"response size", strings.Repeat(comment, maxBody/len(comment)+1) + openAITestChunk("late") + "data: [DONE]\n\n"},
		{"event size", oversized + openAITestChunk("late") + "data: [DONE]\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			text, err := OpenAIStreamChat(ctx, s.URL, "m", []Message{{"user", "hi"}}, nil)
			if err == nil {
				t.Fatalf("oversized stream reported success, text = %q", text)
			}
			if !openAITestLimit(err) {
				t.Errorf("want a size limit error, got %v", err)
			}
		})
	}
}

func TestOpenAIStreamChatRequestLimits(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, openAITestChunk("unexpected"))
	}))
	defer s.Close()
	for _, tc := range []struct {
		name, model string
		history     []Message
	}{
		{"invalid model", "bad id", []Message{{"user", "hi"}}},
		{"empty history", "m", nil},
		{"oversized message", "m", []Message{{"user", strings.Repeat("x", maxBody+1)}}},
	} {
		if _, err := OpenAIStreamChat(context.Background(), s.URL, tc.model, tc.history, nil); err == nil {
			t.Errorf("%s: accepted an invalid request", tc.name)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("invalid requests reached the server: %d", hits.Load())
	}
}

func TestOpenAIStreamChatRefusesRedirect(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/v1/chat/completions" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, openAITestChunk("followed")+"data: [DONE]\n\n")
	}))
	defer s.Close()
	text, err := OpenAIStreamChat(context.Background(), s.URL, "m", []Message{{"user", "hi"}}, nil)
	if err == nil {
		t.Fatalf("redirect was followed, text = %q", text)
	}
	if hits.Load() != 1 {
		t.Errorf("requests = %d, want 1", hits.Load())
	}
}

func TestOpenAICatalog(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	for _, tc := range []struct {
		name, body string
		base       string
		status     int
		ok         bool
	}{
		{"ok", `{"object":"list","data":[{"id":"local/test:latest"},{"id":"local/test:q4"}]}`, "", 200, true},
		{"base with version", `{"object":"list","data":[{"id":"local/test:latest"}]}`, "/v1", 200, true},
		{"empty catalog", `{"data":[]}`, "", 200, false},
		{"paged catalog", `{"data":[{"id":"m"}],"has_more":true}`, "", 200, false},
		{"invalid model id", `{"data":[{"id":"bad id"}]}`, "", 200, false},
		{"http error", `{"error":{"message":"boom"}}`, "", 500, false},
		{"invalid json", `not json`, "", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != http.MethodGet {
					t.Errorf("method = %s", r.Method)
				}
				if r.URL.Path != "/v1/models" {
					t.Errorf("path = %s", r.URL.Path)
				}
				if auth := r.Header.Get("Authorization"); auth != "" {
					t.Errorf("unexpected credential header %q", auth)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			ids, err := OpenAICatalog(context.Background(), s.URL+tc.base)
			if tc.ok {
				if err != nil {
					t.Fatalf("OpenAICatalog: %v", err)
				}
				if len(ids) == 0 || ids[0] != "local/test:latest" {
					t.Errorf("ids = %q", ids)
				}
			} else if err == nil {
				t.Fatalf("expected an error, got %q", ids)
			}
			if hits.Load() != 1 {
				t.Errorf("requests = %d, want 1", hits.Load())
			}
		})
	}
}

func TestOpenAIRejectsRemoteHosts(t *testing.T) {
	for _, base := range []string{"http://192.0.2.1:8080", "https://example.com", "http://127.0.0.1.example", "ftp://127.0.0.1"} {
		if _, err := OpenAICatalog(context.Background(), base); err == nil {
			t.Errorf("accepted %s", base)
		}
		if _, err := OpenAIStreamChat(context.Background(), base, "m", []Message{{"user", "hi"}}, nil); err == nil {
			t.Errorf("accepted %s", base)
		}
	}
}
