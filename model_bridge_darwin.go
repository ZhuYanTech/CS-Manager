package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
)

// The original workspace only needs a model endpoint. For anything other than
// unauthenticated local Messages, the Manager owns credentials and protocol
// conversion. This adapter has no UI, project data or TCP listener.
type modelRoute struct {
	choice modelPrefs
	key    localmodel.APIKey
	manual bool
	ids    []string
}

func (w *window) customRoute() modelRoute {
	p := w.activeChoice
	if p.Model == "" {
		return modelRoute{choice: modelPrefs{Base: w.draft.Base, Model: w.draft.Model, Protocol: localmodel.Anthropic}, key: w.modelKey.APIKey, manual: true}
	}
	r := modelRoute{choice: p, key: w.sessionKeys[p]}
	return w.withSubscriptionCatalog(r)
}

func (w *window) withSubscriptionCatalog(r modelRoute) modelRoute {
	if r.choice.Protocol == chatGPTProtocol && w.subscription != nil {
		for _, m := range w.subscription.catalog.Models {
			r.ids = append(r.ids, m.ID)
		}
	}
	return r
}

// This origin is only an SDK URL placeholder. Both the catalog and model
// calls for a managed provider must use the private socket, even after exit.
const managedOrigin = "http://127.0.0.1:1"

func (r modelRoute) prepare(ctx context.Context, source string) (workspacePrefs, *modelBridge, error) {
	c := r.choice
	p := workspacePrefs{Model: c.Model, Source: source}
	protocol := c.Protocol
	if protocol == magpieProtocol {
		g, err := magpie.Verify(ctx, c.Base)
		if err != nil {
			return p, nil, err
		}
		protocol = localmodel.OpenAI
		if r.key.Mode == "" {
			r.key.Mode = localmodel.Bearer
		}
		if g.Messages {
			protocol = localmodel.Anthropic
		}
	}
	base, err := workspaceOrigin(c.Base)
	if protocol == localmodel.Anthropic && r.key.Value == "" && err == nil && base != managedOrigin {
		p.Base = base
		return p, nil, nil
	}
	switch {
	case protocol == chatGPTProtocol:
		err = nil
	case r.manual:
		r.ids, err = r.key.CustomCatalog(ctx, c.Base)
	default:
		r.ids, err = r.key.ProviderCatalog(ctx, c.Base, protocol)
	}
	if err != nil {
		return p, nil, err
	}
	if !slices.Contains(r.ids, c.Model) {
		return p, nil, errors.New("模型目录中没有所选模型，请在设置中重新选择。")
	}
	layout, err := userWorkspace()
	if err != nil {
		return p, nil, err
	}
	if err = prepareWorkspaceHome(layout); err != nil {
		return p, nil, err
	}
	p.Base = managedOrigin
	// Bind cached builds to a single public configuration. Never hash or
	// persist a provider credential.
	p.Provider = providerID(c, protocol)
	b, err := r.listen(layout.home, p.Provider, protocol)
	return p, b, err
}

func providerID(c modelPrefs, protocol string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Protocol+"\x00"+protocol+"\x00"+c.Base+"\x00"+c.Model+"\x00"+c.Effort)))
}

// Only the same ChatGPT configuration, checked against the current local
// catalog, can reattach to a surviving daemon after a Manager restart.
func (w *window) resumeSubscription() (modelRoute, bool) {
	if w.saved.Provider == "" || w.bridge != nil || w.subscription == nil {
		return modelRoute{}, false
	}
	for _, c := range w.library.items {
		if c.Protocol == chatGPTProtocol && c.Model == w.saved.Model && providerID(c, chatGPTProtocol) == w.saved.Provider && w.checkLatency(c) > 0 {
			return w.withSubscriptionCatalog(modelRoute{choice: c}), true
		}
	}
	return modelRoute{}, false
}

type modelBridge struct{ server *http.Server }

func (w *window) closeModelBridge() {
	if w.bridge != nil {
		w.bridge.server.Close()
		w.bridge = nil
	}
}
func modelSocket(home, provider string) string {
	return filepath.Join(home, ".model-"+provider[:16])
}

func (r modelRoute) listen(home, provider, protocol string) (*modelBridge, error) {
	if !sha256Pattern.MatchString(provider) || checkPrivateDir(home) != nil {
		return nil, errors.New("模型接口目录无效")
	}
	socket := modelSocket(home, provider)
	// An unclean shutdown may leave an unbound socket, never replace a live
	// listener, file or symlink.
	if info, err := os.Lstat(socket); err == nil {
		if info.Mode()&os.ModeSocket == 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return nil, errors.New("模型服务路径已占用")
		}
		conn, err := net.DialTimeout("unix", socket, time.Second)
		if err == nil {
			conn.Close()
			return nil, errors.New("本机模型服务已在运行")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, errors.New("无法确认模型服务状态")
		}
		if err = os.Remove(socket); err != nil {
			return nil, err
		}
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, errors.New("无法打开私有模型接口")
	}
	if err = os.Chmod(socket, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	var chat func(context.Context, string, []localmodel.Message, []byte) (string, error)
	if protocol == chatGPTProtocol {
		chat = func(ctx context.Context, model string, h []localmodel.Message, tools []byte) (string, error) {
			effort := r.choice.Effort
			if model != r.choice.Model {
				effort = ""
			}
			return completeSubscription(ctx, model, effort, h, tools)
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
	s := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10}
	go s.Serve(listener)
	return &modelBridge{s}, nil
}
