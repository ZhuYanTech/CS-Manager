//go:build !darwin

package desktop

func (w *window) pickerPreferred() modelPrefs {
	if len(w.library.items) > 0 {
		return w.library.items[0]
	}
	return modelPrefs{}
}

func (w *window) legacyModels() []string   { return nil }
func (w *window) chooseLegacyModel(string) {}
func (w *window) checkLegacyCatalog()      {}
