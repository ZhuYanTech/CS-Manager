package localmodel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOpenAIChatFirstDeltaBeforeCompletion(t *testing.T) {
	first := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"local"}]}`)
		case "/v1/chat/completions":
			var req struct {
				Model  string
				Stream bool
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "local" || !req.Stream {
				t.Error("expected streaming OpenAI request")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"one\"}}]}\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-first:
			case <-ctx.Done():
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"two\"}}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ids, err := OpenAICatalog(ctx, server.URL)
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	got, err := OpenAIStreamChat(ctx, server.URL, ids[0], []Message{{"user", "test"}}, func(s string) {
		if s == "one" {
			close(first)
		}
	})
	if err != nil || got != "onetwo" {
		t.Fatal(got, err)
	}
}
