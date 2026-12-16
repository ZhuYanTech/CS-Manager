package main

import (
	"strconv"
	"strings"

	"github.com/Cretu/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

// Each form owns its credential. Changing destination also replaces the
// editor, so undo can't restore the old provider's key at a new address.
type sessionKey struct {
	localmodel.APIKey
	revision int
}

func (k *sessionKey) clear() {
	k.Value = ""
	k.revision++
}

func (k *sessionKey) field(c *ui.Context, name string, busy bool) ui.Element {
	return ui.TextInput(c.Key(name+"-"+strconv.Itoa(k.revision)), &k.Value).
		Password().Label("API Key").Placeholder("可选，仅限本次使用").
		OnPaste(func(s string) bool { return strings.ContainsAny(s, "\r\n") }).
		Grow(1).MinWidth(0).Disabled(busy)
}

func (w *window) resetDiagnostics() {
	w.catalogBase, w.models, w.verified = "", nil, modelPrefs{}
	w.notice, w.messages, w.partial = "", nil, ""
}

func (w *window) diagnosticCredentials() localmodel.APIKey {
	key := w.diagnosticKey.APIKey
	key.Mode = localmodel.XAPIKey
	if w.prefs.Protocol == openAIProtocol {
		key.Mode = localmodel.Bearer
	}
	return key
}
