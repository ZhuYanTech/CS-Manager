package desktop

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/macworkspace"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
)

// The original workspace only needs a model endpoint. For anything other than
// unauthenticated local Messages, the Manager owns credentials and protocol
// conversion. This adapter has no UI, project data or TCP listener.
func (w *window) customRoute() modelRoute {
	p := w.activeChoice
	if p.Model == "" {
		return modelRoute{choice: modelPrefs{Base: w.draft.Base, Model: w.draft.Model, Protocol: localmodel.Anthropic}, key: w.modelKey.APIKey, manual: true}
	}
	r := modelRoute{choice: p, key: w.sessionKeys[p]}
	return w.withSubscriptionCatalog(r)
}

func (r modelRoute) prepare(ctx context.Context, source string) (macworkspace.Prefs, *http.Server, error) {
	c := r.choice
	p := macworkspace.Prefs{Model: c.Model, Source: source}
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
	base, err := macworkspace.Origin(c.Base)
	if protocol == localmodel.Anthropic && r.key.Value == "" && err == nil && base != macworkspace.ManagedOrigin {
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
	layout, err := macworkspace.UserLayout()
	if err != nil {
		return p, nil, err
	}
	if err = macworkspace.PrepareHome(layout); err != nil {
		return p, nil, err
	}
	p.Base = macworkspace.ManagedOrigin
	// Bind cached builds to a single public configuration. Never hash or
	// persist a provider credential.
	p.Provider = providerID(c, protocol)
	b, err := macworkspace.Listen(layout.Home, p.Provider, r.handler(protocol, completeSubscription))
	return p, b, err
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

func (w *window) closeModelBridge() {
	if w.bridge != nil {
		w.bridge.Close()
		w.bridge = nil
	}
}
