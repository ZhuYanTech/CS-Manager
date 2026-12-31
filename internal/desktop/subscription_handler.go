package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
)

type modelRoute struct {
	choice modelPrefs
	key    localmodel.APIKey
	manual bool
	ids    []string
}

func providerID(c modelPrefs, protocol string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Protocol+"\x00"+protocol+"\x00"+c.Base+"\x00"+c.Model+"\x00"+c.Effort)))
}

type subscriptionCall func(context.Context, string, string, []localmodel.Message, []byte) (string, error)

// Always runs on the host, including when the caller lives in WSL.
func (r modelRoute) handler(protocol string, complete subscriptionCall) http.Handler {
	var chat func(context.Context, string, []localmodel.Message, []byte) (string, error)
	if protocol == chatGPTProtocol {
		chat = func(ctx context.Context, model string, h []localmodel.Message, tools []byte) (string, error) {
			effort := r.choice.Effort
			if model != r.choice.Model {
				effort = ""
			}
			return complete(ctx, model, effort, h, tools)
		}
	}
	rows := make([]map[string]string, 0, len(r.ids))
	for _, id := range r.ids {
		rows = append(rows, map[string]string{"id": id})
	}
	catalog, _ := json.Marshal(map[string]any{"data": rows, "has_more": false})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(catalog)
	})
	serve := func(w http.ResponseWriter, req *http.Request) {
		if r.choice.Protocol == magpieProtocol {
			if _, err := magpie.Verify(req.Context(), r.choice.Base); err != nil {
				http.Error(w, "Magpie unavailable", 503)
				return
			}
		}
		r.key.ServeMessages(w, req, r.choice.Base, protocol, r.ids, chat)
	}
	mux.HandleFunc("POST /v1/messages", serve)
	mux.HandleFunc("POST /v1/messages/count_tokens", serve)

	return mux
}

func (w *window) withSubscriptionCatalog(r modelRoute) modelRoute {
	if r.choice.Protocol == chatGPTProtocol && w.subscription != nil {
		for _, m := range w.subscription.catalog.Models {
			r.ids = append(r.ids, m.ID)
		}
	}
	return r
}
