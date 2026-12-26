package managere2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (m *manager) launcher(inspect, compact bool) map[string]any {
	m.field("workspace-source")
	bounds := m.window("content").Bounds
	if compact {
		m.require(bounds.Width == 690 && bounds.Height == 480, "unexpected minimum window size")
	}
	m.until("release check", func(nodes tree) bool { return !nodes.mentions("正在检查更新…") })
	m.capture(m.main, "manager-official")
	nodes := m.nodes()
	for _, label := range []string{"API Key", "模型配置", "服务地址", "本机连接诊断"} {
		m.require(nodes.label(label).ID == "", "model information leaked into original mode")
	}
	for _, label := range []string{"检查管理器更新", "检查版本", "选择应用…", "模型管理"} {
		m.require(nodes.label(label).Bounds.Height > 0, "missing launcher control: "+label)
	}
	if inspect {
		m.require((nodes.label("启动 APP").ID != "" || nodes.label("APP 运行中").ID != "") &&
			(nodes.label("启动网页端").ID != "" || nodes.label("打开网页端").ID != ""), "installed build not ready")
	} else {
		m.require(nodes.enabled("install").ID != "" && nodes.enabled("workspace-window").ID == "" &&
			nodes.enabled("workspace-browser").ID == "", "missing installation not guided")
	}
	m.pressLabel("自定义模型")
	m.pressLabel("模型管理")
	m.field("endpoint")
	nodes = m.nodes()
	m.require(nodes.label("本机连接诊断").ID == "" && nodes.label("发送").ID == "", "unexpected test chat")
	m.capture(m.main, "manager-library")
	m.pressLabel("Claude Science")
	endpoint := m.field("workspace-endpoint")
	m.capture(m.main, "manager-local-setup")
	m.act(endpoint, "setValue", m.provider.URL)
	m.press("workspace-catalog")
	m.require(m.field("workspace-model").Value == modelA, "wrong default model")
	m.capture(m.main, "manager-models")
	m.require(slices.Equal(m.provider.records(), []requestRecord{{catalogRoute, "anonymous", ""}}), "catalog discovery sent an unexpected request")
	return map[string]any{"native_ui": "passed", "window_size": []float64{bounds.Width, bounds.Height},
		"expanded_launcher": "passed", "model_library_navigation": "passed", "catalog": "passed"}
}

func (m *manager) selectSecondModel() {
	m.press("workspace-model")
	m.pressLabel(modelB)
	m.until("second model", func(nodes tree) bool { return nodes.enabled("workspace-model").Value == modelB })
}

func (m *manager) enterKey(value string) {
	for _, n := range m.nodes() {
		key, _ := n.Key.(string)
		if strings.HasPrefix(key, "workspace-key-") {
			m.require(slices.Contains(n.States, "password"), "key field is unprotected")
			m.act(n, "setValue", value)
			m.until("reset after key edit", func(nodes tree) bool { return nodes.enabled("workspace-model").ID == "" })
			return
		}
	}
	m.t.Fatal("key field missing")
}

func (m *manager) catalog(report map[string]any) {
	m.selectSecondModel()
	m.require(len(m.provider.records()) == 1, "model selection sent a provider request")
	m.capture(m.main, "manager-selection")
	m.enterKey("invalid")
	m.press("workspace-catalog")
	m.until("401 notice", func(nodes tree) bool { return nodes.mentions("401") })
	m.capture(m.main, "manager-unauthorized")
	m.enterKey(m.provider.secret)
	for _, mode := range []string{"bearer", "x-api-key"} {
		if mode == "x-api-key" {
			m.press("workspace-auth")
			m.pressLabel(mode)
			m.until("reset after auth change", func(nodes tree) bool {
				return nodes.enabled("workspace-auth").Value == mode && nodes.enabled("workspace-model").ID == ""
			})
		}
		m.press("workspace-catalog")
		m.field("workspace-model")
		rows := m.provider.records()
		m.require(rows[len(rows)-1].auth == mode, "wrong auth mode")
		m.require(m.nodes().enabled("workspace-window").ID == "", "key would be dropped during launch")
		m.selectSecondModel()
		m.capture(m.main, "manager-"+mode)
	}
	endpoint := strings.Replace(m.provider.URL, "127.0.0.1", "localhost", 1) + "/v1"
	m.act(m.field("workspace-endpoint"), "setValue", endpoint)
	m.press("workspace-catalog")
	m.until("401 notice for new endpoint", func(nodes tree) bool { return nodes.mentions("401") })
	auth := []string{"anonymous", "invalid", "bearer", "x-api-key", "anonymous"}
	var want []requestRecord
	var requests [][2]string
	for _, mode := range auth {
		want = append(want, requestRecord{catalogRoute, mode, ""})
		requests = append(requests, [2]string{"GET", "/v1/models?limit=100"})
	}
	m.require(slices.Equal(m.provider.records(), want), "unexpected catalog requests or auth sequence")
	m.check(filepath.WalkDir(m.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || (d.Name() != "manager.log" && filepath.Ext(path) != ".json") {
			return nil
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte(m.provider.secret)) {
			return fmt.Errorf("test API key persisted to disk")
		}
		return err
	}))
	report["catalog_selection_only_get"] = "passed"
	report["masked_input"] = "passed"
	report["key_reset"] = "passed"
	report["authorization_sequence"] = auth
	report["provider_requests"] = requests
}

// Check the custom-mode field in the same tree as the launch action, so a
// navigation regression cannot accidentally open the user's official app.
func (m *manager) launchEntry(key string) node {
	var entry node
	m.until(key, func(nodes tree) bool {
		entry = nodes.enabled(key)
		return entry.ID != "" && nodes.enabled("workspace-endpoint").ID != ""
	})
	return entry
}

func (m *manager) openApp(timeout time.Duration) daemon {
	entry := m.launchEntry("workspace-window")
	start := time.Now()
	m.act(entry, "press", "")
	m.page = m.waitWindow("page", timeout).ID
	m.t.Logf("APP click to WebView window: %v", time.Since(start).Round(time.Millisecond))
	return m.control("status")
}

func (m *manager) stop() {
	m.pressLabel("停止后台")
	m.pressLabel("确认停止")
	m.wait("stopped workspace", 50*time.Second, func() bool {
		return m.stopped() && m.window("page").ID == 0
	})
	m.page = 0
}

func (m *manager) openWeb(count int) daemon {
	label, timeout := "打开网页端", 45*time.Second
	if m.stopped() {
		label, timeout = "启动网页端", 210*time.Second
	}
	entry := m.launchEntry("workspace-browser")
	m.require(entry.Label == label, "unexpected web entry state")
	start := time.Now()
	m.act(entry, "press", "")
	handoff := filepath.Join(m.root, "browser-handoff")
	if count == 1 {
		m.until("visible startup progress", func(nodes tree) bool {
			return nodes.mentions("正在打开网页端") && nodes.mentions("已用 ") && nodes.mentions("第 1/3 步")
		})
		m.until("waiting for service readiness", func(nodes tree) bool {
			return nodes.mentions("等待本机服务就绪") && nodes.mentions("第 2/3 步") && nodes.enabled("workspace-window").ID == ""
		})
		m.capture(m.main, "launch-progress")
	}
	m.wait("fresh browser handoff", timeout, func() bool {
		nodes := m.nodes()
		m.require(!nodes.mentions("无法打开网页端"), "browser handoff rejected")
		data, err := os.ReadFile(handoff)
		return err == nil && strings.HasPrefix(string(data), fmt.Sprintf("%d ", count)) &&
			nodes.enabled("workspace-browser").Label == "打开网页端"
	})
	m.t.Logf("browser click %d to handoff: %v", count, time.Since(start).Round(time.Millisecond))
	live := m.control("status")
	data, err := os.ReadFile(handoff)
	m.check(err)
	m.require(string(data) == fmt.Sprintf("%d %d", count, live.Port), "incorrect browser port")
	return live
}

func (m *manager) catalogOnlySince(offset int) {
	m.t.Helper()
	for _, row := range m.provider.records()[offset:] {
		m.require(row == (requestRecord{catalogRoute, "anonymous", ""}), "unexpected automatic provider request")
	}
}

func (m *manager) migrateRunningWorkspace(old daemon) daemon {
	m.t.Helper()
	// The receipt is outside the signed bundle. Mark this private live daemon
	// as revision 7 after the launcher cached its status, then use its APP button.
	path := filepath.Join(m.root, "support/escape-workspace/builds/current/manager-receipt.json")
	raw, err := os.ReadFile(path)
	m.check(err)
	var receipt map[string]json.RawMessage
	m.check(json.Unmarshal(raw, &receipt))
	var current int
	m.check(json.Unmarshal(receipt["runtime_revision"], &current))
	m.require(current > 7, "new workspace still has the old runtime revision")
	receipt["runtime_revision"] = json.RawMessage("7")
	raw, err = json.Marshal(receipt)
	m.check(err)
	m.check(os.WriteFile(path, raw, 0600))
	m.act(m.launchEntry("workspace-window"), "press", "")
	m.until("outdated runtime rejected", func(nodes tree) bool {
		return nodes.mentions("当前工作区与已保存配置不符") && nodes.enabled("workspace-window").ID == "" && nodes.enabled("workspace-browser").ID == ""
	})
	m.require(m.window("page").ID == 0 && m.control("status") == old, "opening the old workspace changed its window or daemon")
	m.stop()
	fresh := m.openWeb(3)
	m.require(fresh.StartedAt != old.StartedAt, "migration reused the old daemon generation")
	raw, err = os.ReadFile(path)
	m.check(err)
	var rebuilt struct {
		Runtime int `json:"runtime_revision"`
	}
	m.check(json.Unmarshal(raw, &rebuilt))
	m.require(rebuilt.Runtime == current, "migration did not rebuild the current runtime")
	return fresh
}

func (m *manager) entries(report map[string]any) {
	session := m.openWeb(1)
	m.require(m.window("page").ID == 0 && m.nodes().enabled("workspace-window").ID != "", "web launch blocked APP")
	m.capture(m.main, "web-running")
	m.require(m.openWeb(2) == session, "reopening web restarted the daemon")
	session = m.migrateRunningWorkspace(session)
	m.require(m.openApp(210*time.Second) == session, "APP did not share the running daemon")
	m.until("independent APP state", func(nodes tree) bool {
		return nodes.enabled("workspace-window").Label == "返回 APP" && nodes.enabled("workspace-browser").Label == "打开网页端"
	})
	m.capture(m.main, "app-open")
	m.require(m.openWeb(4) == session, "APP and web did not share the daemon")
	m.press("workspace-window")
	m.require(m.window("page").ID == m.page && m.control("status") == session, "returning to APP replaced the window or daemon")
	const draft = "http://localhost:3426"
	m.act(m.field("workspace-endpoint"), "setValue", draft)
	m.require(m.openWeb(5) == session, "pending edit changed running workspace")
	m.require(m.field("workspace-endpoint").Value == draft, "web access discarded draft")
	m.pressLabel("取消更改")
	m.stop()
	m.launchEntry("workspace-window")
	m.launchEntry("workspace-browser")
	m.capture(m.main, "stopped")
	m.catalogOnlySince(0)
	report["isolated_native_app_window"] = "passed"
	report["runtime_revision_migration"] = "passed"
	report["fresh_browser_handoffs"] = 5
	report["same_daemon"] = "passed"
	report["model_draft_preserved"] = "passed"
	report["stop"] = "passed"
}
