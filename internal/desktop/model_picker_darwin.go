package desktop

import (
	"context"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

func (w *window) pickerPreferred() modelPrefs {
	if w.activeChoice.Model != "" {
		return w.activeChoice
	}
	return modelPrefs{Base: w.draft.Base, Model: w.draft.Model, Protocol: localmodel.Anthropic}
}

// Direct connections created by the former local-service page have no library
// entry. Keep their authentication mode and workspace ID rules intact.
func (w *window) legacyModels() []string {
	if w.activeChoice.Model != "" || w.draft.Provider != "" {
		return nil
	}
	if w.hasCatalog() {
		return w.catalogModels
	}
	if !w.legacyChecked && w.saved == w.draft && w.saved.Base != "" && w.saved.Model != "" {
		return []string{w.saved.Model}
	}
	return nil
}

func (w *window) chooseLegacyModel(id string) { w.draft.Model = id }

func (w *window) checkLegacyCatalog() {
	p, key := w.draft, w.modelKey.APIKey
	// The legacy default includes an address even on a clean installation.
	if w.saved.Model == "" || p.Base == "" || p.Base != w.saved.Base || p.Provider != "" || w.activeChoice.Model != "" {
		return
	}
	w.legacyChecked = true
	w.catalogBase, w.catalogModels, w.catalogElapsed = "", nil, 0
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	epoch := w.pickerEpoch
	w.pickerCancel = cancel
	go func() {
		defer cancel()
		start := time.Now()
		ids, err := key.CustomCatalog(ctx, p.Base)
		d := catalogLatency(time.Since(start))
		w.post(func() {
			if w.pickerEpoch != epoch {
				return
			}
			w.pickerCancel = nil
			if err == nil && w.draft == p && w.modelKey.APIKey == key {
				w.catalogBase, w.catalogModels, w.catalogElapsed = p.Base, ids, d
			}
		})
	}()
}
