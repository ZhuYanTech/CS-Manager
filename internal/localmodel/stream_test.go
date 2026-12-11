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

func TestStreamChatJSONFallback(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","content":[{"type":"text","text":"a"},{"type":"thinking"},{"type":"text","text":"b"}]}`)
	}))
	defer s.Close()
	var chunks []string
	text, err := StreamChat(context.Background(), s.URL, "m", []Message{{"user", "hi"}}, func(s string) { chunks = append(chunks, s) })
	if err != nil || text != "ab" || !reflect.DeepEqual(chunks, []string{"ab"}) || hits.Load() != 1 {
		t.Fatalf("text=%q chunks=%q hits=%d err=%v", text, chunks, hits.Load(), err)
	}
}

func TestStreamChatFailures(t *testing.T) {
	comment := ":" + strings.Repeat("x", 1021) + "\n\n"
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"status", "", "503", 503},
		{"error event", `data: {"type":"error","error":{"message":"busy"}}` + "\n\n", "busy", 200},
		{"missing stop", `data: {"type":"message_delta"}` + "\n\n", "message_stop", 200},
		{"malformed JSON", "data: {\n\n", "unexpected end", 200},
		{"event size", strings.Repeat(":x\n", maxEvent/3+1), "event exceeds size limit", 200},
		{"response size", strings.Repeat(comment, maxBody/len(comment)+1), "response exceeds size limit", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			_, err := StreamChat(context.Background(), s.URL, "m", []Message{{"user", "hi"}}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q in error, got %v", tc.want, err)
			}
		})
	}
}

func TestStreamChatCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"first"}}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	_, err := StreamChat(ctx, s.URL, "m", []Message{{"user", "hi"}}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestStreamChatIncremental(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Stream bool }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !payload.Stream || r.URL.Path != "/v1/messages" || r.Method != "POST" {
			t.Error("invalid streaming request")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		io.WriteString(w, ": keepalive\r\nevent: content_block_delta\r\ndata: {\"type\":\"content_block_delta\",\r\n")
		w.(http.Flusher).Flush()
		io.WriteString(w, "data: \"delta\":{\"type\":\"text_delta\",\"text\":\"one\"}}\r\n\r\n")
		w.(http.Flusher).Flush()
		select {
		case <-first:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"two\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	var chunks []string
	text, err := StreamChat(ctx, s.URL, "m", []Message{{"user", "hello"}}, func(chunk string) {
		chunks = append(chunks, chunk)
		if len(chunks) == 1 {
			close(first)
		}
	})
	if err != nil || text != "onetwo" || !reflect.DeepEqual(chunks, []string{"one", "two"}) {
		t.Fatalf("StreamChat = %q, %v, callbacks %q", text, err, chunks)
	}
}
