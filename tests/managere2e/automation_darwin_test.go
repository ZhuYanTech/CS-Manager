package managere2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type dimensions struct{ Width, Height float64 }

type window struct {
	ID     int
	Kind   string
	Bounds dimensions
}

type node struct {
	ID, Label, Value string
	Key              any // MyGo keys can also be numbers or booleans.
	Bounds           dimensions
	States           []string
}

type tree []node

func (nodes tree) enabled(key string) node {
	for _, n := range nodes {
		if n.Key == key && !slices.Contains(n.States, "disabled") {
			return n
		}
	}
	return node{}
}

func (nodes tree) label(label string) node {
	for _, n := range nodes {
		if n.Label == label {
			return n
		}
	}
	return node{}
}

func (nodes tree) mentions(text string) bool {
	return slices.ContainsFunc(nodes, func(n node) bool { return strings.Contains(n.Label, text) })
}

// A separate connection per command keeps a navigation timeout from corrupting
// the next response. Never include request parameters, page URLs, script values
// or server error messages in diagnostics.
func (m *manager) rpc(method string, params map[string]any, out any) error {
	conn, err := net.DialTimeout("unix", filepath.Join(m.root, "manager.sock"), 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(12 * time.Second)); err != nil {
		return err
	}
	if err := json.NewEncoder(conn).Encode(map[string]any{"id": 1, "method": method, "params": params}); err != nil {
		return err
	}
	var response struct {
		ID     int
		Result json.RawMessage
		Error  *struct{ Code string }
	}
	if err := json.NewDecoder(io.LimitReader(conn, 32<<20)).Decode(&response); err != nil {
		return fmt.Errorf("reading %s response: %w", method, err)
	}
	if response.Error != nil {
		return fmt.Errorf("automation %s: %s", method, response.Error.Code)
	}
	if method == "tree" && m.provider.secret != "" && bytes.Contains(response.Result, []byte(m.provider.secret)) {
		return errors.New("accessibility tree exposed the test API key")
	}
	if response.ID != 1 || json.Unmarshal(response.Result, out) != nil {
		return fmt.Errorf("invalid %s response", method)
	}
	return nil
}

func (m *manager) wait(stage string, timeout time.Duration, ready func() bool) {
	m.t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for !ready() {
		select {
		case <-m.ctx.Done():
			m.t.Fatalf("interrupted during %s", stage)
		case <-m.done:
			m.t.Fatalf("Manager exited during %s", stage)
		case <-deadline.C:
			m.t.Fatalf("timed out waiting for %s", stage)
		case <-tick.C:
		}
	}
}

func (m *manager) window(kind string) window {
	var result struct{ Windows []window }
	m.check(m.rpc("windows", nil, &result))
	for _, w := range result.Windows {
		if w.Kind == kind {
			return w
		}
	}
	return window{}
}

func (m *manager) waitWindow(kind string, timeout time.Duration) window {
	var found window
	m.wait(kind+" window", timeout, func() bool {
		found = m.window(kind)
		return found.ID != 0
	})
	return found
}

func (m *manager) nodes() tree {
	var result struct{ Nodes tree }
	m.check(m.rpc("tree", map[string]any{"window": m.main}, &result))
	return result.Nodes
}

func (m *manager) until(stage string, ready func(tree) bool) {
	m.t.Helper()
	m.wait(stage, 20*time.Second, func() bool { return ready(m.nodes()) })
}

func (m *manager) field(key string) node {
	var found node
	m.until(key, func(nodes tree) bool {
		found = nodes.enabled(key)
		return found.ID != ""
	})
	return found
}

func (m *manager) act(n node, action, text string) {
	m.t.Helper()
	m.check(m.rpc("act", map[string]any{"window": m.main, "id": n.ID, "action": action, "text": text}, &struct{}{}))
}

func (m *manager) press(key string) {
	m.act(m.field(key), "press", "")
}

func (m *manager) pressLabel(label string) {
	var found node
	m.until(label, func(nodes tree) bool {
		for _, n := range nodes {
			if n.Label == label && !slices.Contains(n.States, "disabled") {
				found = n
				return true
			}
		}
		return false
	})
	m.act(found, "press", "")
}

func (m *manager) capture(id int, name string) {
	if m.evidence == "" {
		return
	}
	var shot struct {
		PNG           []byte
		Width, Height int
	}
	m.check(m.rpc("capture", map[string]any{"window": id}, &shot))
	config, err := png.DecodeConfig(bytes.NewReader(shot.PNG))
	if err != nil || config.Width != shot.Width || config.Height != shot.Height {
		m.t.Fatal("invalid window capture")
	}
	m.check(os.WriteFile(filepath.Join(m.evidence, name+".png"), shot.PNG, 0600))
}

func (m *manager) eval(script string, out any) error {
	return m.rpc("eval", map[string]any{"window": m.page, "script": script}, &struct{ Value any }{out})
}

func (m *manager) script(script string) bool {
	var ok bool
	m.check(m.eval(script, &ok))
	return ok
}

func (m *manager) waitScript(stage, script string) {
	m.t.Helper()
	m.wait(stage, 20*time.Second, func() bool { return m.script(script) })
}
