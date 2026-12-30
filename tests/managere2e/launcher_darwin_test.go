package managere2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// The catalog tests intentionally never press a launch button. The isolated
// workspace tests also require the selected mode in the same accessibility
// tree as the launch control before authorizing any action.
func (nodes tree) checked(label string) bool {
	return slices.Contains(nodes.label(label).States, "checked")
}

func (nodes tree) onPage(page string) bool {
	for _, label := range []string{"原生模式", "自定义模式", "系统配置"} {
		if nodes.label(label).Bounds.Height <= 0 || nodes.checked(label) != (page == label) {
			return false
		}
	}
	return true
}

var durationMS = regexp.MustCompile(`[0-9]+\s*ms\b`)

func (nodes tree) reportsLatency() bool {
	return slices.ContainsFunc(nodes, func(n node) bool { return durationMS.MatchString(n.Label) })
}

func (m *manager) customHome() {
	m.t.Helper()
	m.pressLabel("自定义模式")
	m.until("custom launcher", func(nodes tree) bool {
		return nodes.onPage("自定义模式") && nodes.label("跟随系统").ID != ""
	})
}

func (m *manager) checkSettings() {
	m.t.Helper()
	m.until("settings open on model configuration", func(nodes tree) bool {
		return nodes.onPage("系统配置") && nodes.label("模型配置").ID != "" && nodes.label("系统更新").ID != ""
	})
	nodes := m.nodes()
	for _, label := range []string{"设置", "返回首页", "外观", "跟随系统", "浅色", "深色"} {
		m.require(nodes.label(label).ID == "", "unexpected control on settings page: "+label)
	}
}

func (m *manager) editAPI() {
	m.t.Helper()
	m.pressLabel("系统配置")
	m.checkSettings()
	if !m.nodes().checked("模型库") {
		m.pressLabel("模型库")
	}
	m.until("library or open draft", func(nodes tree) bool {
		return nodes.enabled("编辑模型").ID != "" || nodes.enabled("endpoint").ID != ""
	})
	if m.nodes().enabled("endpoint").ID == "" {
		m.press("编辑模型")
	}
	m.field("endpoint")
}

func (m *manager) checkNoChat() {
	m.t.Helper()
	for _, n := range m.nodes() {
		key, _ := n.Key.(string)
		m.require(!strings.HasPrefix(key, "desk-") && key != "open-desk" && key != "use-subscription" && key != "use-gateway" && key != "use-api", "unexpected chat control")
		m.require(n.Label != "发送" && n.Label != "打开工作区" && n.Label != "新对话", "unexpected conversation action")
	}
}

func (m *manager) checkLauncher() {
	m.t.Helper()
	m.checkNoChat()
	nodes := m.nodes()
	m.require(nodes.label("启动 Claude").ID == "", "retired Claude desktop entry on launcher")
	if app, web := nodes.label("启动 APP"), nodes.label("启动网页端"); app.ID != "" && web.ID != "" {
		m.require(app.Bounds == web.Bounds, "unequal desktop and browser launch targets")
	}
	m.require(nodes.onPage("原生模式") || nodes.onPage("自定义模式"), "invalid launcher navigation")
	for _, label := range []string{"跟随系统", "浅色", "深色"} {
		m.require(nodes.label(label).Bounds.Height > 0, "missing appearance option: "+label)
	}
	for _, label := range []string{"设置", "返回首页", "模型配置", "系统更新", "API Key", "Base URL", "获取模型", "选择应用…", "检查版本", "管理器更新"} {
		m.require(nodes.label(label).ID == "", "settings exposed on launcher: "+label)
	}
}

func (m *manager) customAPICatalog() {
	m.t.Helper()
	// A single-entry provider must fill in the ID without typing or sending a message.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 || r.Method != "GET" || r.RequestURI != "/v1/models" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			m.t.Error("unexpected custom API request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"fixture-model"}]}`)
	}))
	defer server.Close()
	m.act(m.field("endpoint"), "setValue", server.URL+"/v1")
	m.press("fetch")
	m.until("custom API catalog and latency", func(nodes tree) bool {
		return nodes.mentions("1 个模型") && nodes.reportsLatency() && nodes.enabled("save").ID != ""
	})
	m.require(calls.Load() == 1, "expected a single custom API catalog request")
	m.checkNoChat()
	m.capture(m.main, "manager-library")
}

func (m *manager) captureLauncher(name string) {
	if m.evidence != "" {
		// Selection updates before the launcher's 320 ms color transition ends.
		time.Sleep(400 * time.Millisecond)
		m.capture(m.main, name)
	}
}

func (m *manager) launcher(inspect, compact bool) map[string]any {
	m.until("native launcher", func(nodes tree) bool {
		return nodes.onPage("原生模式") && !slices.Contains(nodes.label("自定义模式").States, "disabled")
	})
	bounds := m.window("content").Bounds
	m.require(m.nodes().checked("跟随系统"), "first launch should follow system appearance")
	appearance := "浅色"
	if compact {
		m.require(bounds.Width == 620 && bounds.Height == 444, "unexpected minimum window size")
		appearance = "深色"
	}
	m.pressLabel(appearance)
	m.until("launcher appearance", func(nodes tree) bool { return nodes.checked(appearance) })
	m.checkLauncher()
	if inspect {
		m.until("installed launcher", func(nodes tree) bool {
			return (nodes.label("启动 APP").ID != "" || nodes.label("APP 运行中").ID != "") &&
				(nodes.label("启动网页端").ID != "" || nodes.label("打开网页端").ID != "")
		})
	} else {
		nodes := m.nodes()
		m.require(nodes.enabled("workspace-window").ID == "" && nodes.enabled("workspace-browser").ID == "", "launch enabled without an installed bundle")
	}
	m.captureLauncher("manager-official")
	m.pressLabel("系统配置")
	m.checkSettings()
	m.pressLabel("原生模式")
	m.until("native appearance after settings", func(nodes tree) bool {
		return nodes.onPage("原生模式") && nodes.checked(appearance)
	})
	m.customHome()
	m.require(m.nodes().checked(appearance), "appearance changed when switching modes")
	m.pressLabel("跟随系统")
	m.until("restore system appearance", func(nodes tree) bool { return nodes.checked("跟随系统") })
	m.pressLabel(appearance)
	m.until("custom appearance", func(nodes tree) bool { return nodes.checked(appearance) })
	m.checkLauncher()
	m.captureLauncher("manager-custom")
	if inspect {
		m.press("configure-models")
	} else {
		m.pressLabel("系统配置")
	}
	m.checkSettings()
	nodes := m.nodes()
	for _, label := range []string{"模型库", "Magpie", "ChatGPT", "更新日志", "自动检查更新", "检查更新"} {
		m.require(nodes.label(label).ID != "", "missing settings entry: "+label)
	}
	for _, label := range []string{"本机服务", "安装管理", "管理器更新"} {
		m.require(nodes.label(label).ID == "", "obsolete settings entry: "+label)
	}
	// The read-only account fixture can finish before or after settings open.
	if !nodes.checked("ChatGPT") {
		m.pressLabel("ChatGPT")
	}
	m.field("subscription-test")
	m.checkNoChat()
	nodes = m.nodes()
	m.require(nodes.mentions("Pro") && nodes.label("ChatGPT Pro").ID == "", "account plan mixed with source")
	m.press("subscription-test")
	m.until("read-only subscription latency", func(nodes tree) bool {
		return nodes.enabled("subscription-test").ID != "" && nodes.reportsLatency() && nodes.mentions("1 个模型")
	})
	m.captureLauncher("manager-subscription")
	m.pressLabel("Magpie")
	m.field("gateway-url")
	m.until("gateway catalog", func(nodes tree) bool { return nodes.mentions("12 个模型") && nodes.reportsLatency() })
	m.checkNoChat()
	m.capture(m.main, "manager-magpie")
	m.pressLabel("模型库")
	m.customAPICatalog()
	// Use the same editor for a saved provider with several models.
	m.act(m.field("endpoint"), "setValue", m.provider.URL+"/v1")
	m.act(m.field("model-id"), "setValue", modelA)
	if m.provider.secret == "" {
		m.chooseAnthropic()
	}
	m.fetchCatalog()
	m.require(m.field("model-id").Value == modelA, "wrong default model")
	m.capture(m.main, "manager-models")
	m.require(slices.Equal(m.provider.records(), []requestRecord{{providerRoute, "anonymous"}}), "catalog discovery sent an unexpected request")
	m.press("save")
	m.field("编辑模型")
	// The catalog modes test both authentication protocols in the editor
	// before leaving settings. The workspace modes use an anonymous service.
	if m.provider.secret == "" {
		m.configuredHome(inspect)
	}
	return map[string]any{
		"native_ui": "passed", "window_size": []float64{bounds.Width, bounds.Height},
		"minimal_launcher": "passed", "settings_navigation": "passed",
		"subscription_latency": "passed", "magpie_catalog": "passed", "custom_api_catalog": "passed",
		"model_library_navigation": "passed", "catalog": "passed",
	}
}

func (m *manager) chooseAnthropic() {
	m.press("protocol")
	m.pressLabel("Anthropic Messages")
	m.until("protocol change", func(nodes tree) bool {
		return nodes.enabled("protocol").Value == "Anthropic Messages" && nodes.enabled("fetch").Label == "获取模型"
	})
}

func (m *manager) fetchCatalog() {
	m.press("fetch")
	m.until("provider catalog", func(nodes tree) bool {
		return nodes.mentions("2 个模型") && nodes.reportsLatency() && nodes.enabled("fetch").Label == "刷新目录"
	})
}

func (m *manager) configuredHome(inspect bool) {
	m.customHome()
	m.checkLauncher()
	if inspect {
		m.field("model-picker")
		m.launchEntry("workspace-window")
		m.launchEntry("workspace-browser")
	} else {
		// Configuring a model cannot substitute a different app for Science.
		nodes := m.nodes()
		m.require(nodes.enabled("install").ID != "" && nodes.enabled("workspace-window").ID == "" &&
			nodes.enabled("workspace-browser").ID == "", "configured custom mode lost its installation requirement")
	}
	m.captureLauncher("manager-configured")
}

func (m *manager) enterKey(value string) {
	for _, n := range m.nodes() {
		key, _ := n.Key.(string)
		if strings.HasPrefix(key, "catalog-key-") {
			m.require(slices.Contains(n.States, "password"), "key field is unprotected")
			m.act(n, "setValue", value)
			m.until("reset after key edit", func(nodes tree) bool { return nodes.enabled("fetch").Label == "获取模型" })
			return
		}
	}
	m.t.Fatal("key field missing")
}

func (m *manager) catalog(report map[string]any) {
	m.press("编辑模型")
	m.require(m.field("model-id").Value == modelA, "settings navigation lost selected model")
	m.act(m.field("model-id"), "setValue", modelB)
	m.until("second model", func(nodes tree) bool { return nodes.enabled("model-id").Value == modelB })
	m.require(len(m.provider.records()) == 1, "model selection sent a provider request")
	m.capture(m.main, "manager-selection")
	m.enterKey("invalid")
	m.press("fetch")
	m.until("401 notice", func(nodes tree) bool { return nodes.mentions("401") })
	m.capture(m.main, "manager-unauthorized")
	for _, mode := range []string{"bearer", "x-api-key"} {
		if mode == "x-api-key" {
			m.chooseAnthropic()
		}
		m.enterKey(m.provider.secret)
		m.fetchCatalog()
		rows := m.provider.records()
		m.require(rows[len(rows)-1].auth == mode, "wrong auth mode")
		m.capture(m.main, "manager-"+mode)
	}
	m.press("save")
	m.field("编辑模型")
	inspect := os.Getenv("CS_MANAGER_E2E_INSPECT_INSTALLED") == "1"
	if inspect {
		for _, source := range []struct{ label, button string }{{"Magpie", "gateway-prefer"}, {"ChatGPT", "subscription-prefer"}} {
			m.pressLabel(source.label)
			m.press(source.button)
			m.until(source.label+" preferred", func(nodes tree) bool {
				return nodes.label("已设为首选").ID != ""
			})
		}
	}
	m.configuredHome(inspect)
	auth := []string{"anonymous", "invalid", "bearer", "x-api-key"}
	if inspect {
		auth = append(auth, "x-api-key") // automatic catalog check on returning to custom mode
		m.press("model-picker")
		api := "自定义 API · " + m.provider.URL + "/v1 · Anthropic Messages · "
		m.until("grouped model picker", func(nodes tree) bool {
			return nodes.label("ChatGPT 订阅 · gpt-demo").ID != "" && nodes.label("Magpie · demo/model-11").ID != "" &&
				nodes.label(api+modelA).ID != "" && nodes.label(api+modelB).ID != ""
		})
		m.capture(m.main, "manager-model-picker")
		before := len(m.provider.records())
		m.pressLabel(api + modelA)
		m.until("switch preferred model", func(nodes tree) bool {
			return nodes.enabled("model-picker").Value == modelA && nodes.enabled("workspace-window").ID != ""
		})
		m.require(len(m.provider.records()) == before, "switching models sent a provider request")
		report["grouped_model_picker"] = "passed"
	}
	m.editAPI()
	endpoint := strings.Replace(m.provider.URL, "127.0.0.1", "localhost", 1) + "/v1"
	m.act(m.field("endpoint"), "setValue", endpoint)
	m.press("fetch")
	m.until("401 notice for new endpoint", func(nodes tree) bool { return nodes.mentions("401") })
	auth = append(auth, "anonymous")
	var want []requestRecord
	var requests [][2]string
	for _, mode := range auth {
		want = append(want, requestRecord{providerRoute, mode})
		requests = append(requests, [2]string{"GET", "/v1/models"})
	}
	m.require(slices.Equal(m.provider.records(), want), "unexpected catalog requests or auth sequence")
	m.checkKeyNotPersisted()
	report["catalog_selection_only_get"] = "passed"
	report["masked_input"] = "passed"
	report["key_reset"] = "passed"
	report["authorization_sequence"] = auth
	report["provider_requests"] = requests
}

func (m *manager) checkKeyNotPersisted() {
	m.t.Helper()
	m.require(m.provider.secret != "", "missing fixture key")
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
}

// Check the custom-mode radio in the same tree as the launch action, so a
// navigation regression cannot accidentally open the user's official app.
func (m *manager) launchEntry(key string) node {
	var entry node
	m.until(key, func(nodes tree) bool {
		entry = nodes.enabled(key)
		return entry.ID != "" && nodes.onPage("自定义模式")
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

func (m *manager) requireCatalogOnly() {
	m.t.Helper()
	for _, row := range m.provider.records() {
		m.require(row.auth == "anonymous" && (row.route == catalogRoute || row.route == providerRoute), "unexpected automatic provider request")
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
	m.projects(session)
	m.require(m.defaultModel() == modelA, "APP lost the configured model after the web launch")
	m.capture(m.page, "shared-projects")
	m.until("independent APP state", func(nodes tree) bool {
		return nodes.enabled("workspace-window").Label == "返回 APP" && nodes.enabled("workspace-browser").Label == "打开网页端"
	})
	m.capture(m.main, "app-open")
	m.require(m.openWeb(4) == session, "APP and web did not share the daemon")
	m.act(m.launchEntry("workspace-window"), "press", "")
	m.require(m.window("page").ID == m.page && m.control("status") == session, "returning to APP replaced the window or daemon")
	const draft = "http://localhost:3426"
	m.editAPI()
	m.act(m.field("endpoint"), "setValue", draft)
	m.until("draft entered", func(nodes tree) bool {
		return nodes.enabled("endpoint").Value == draft && nodes.enabled("cancel").ID != ""
	})
	m.customHome()
	m.require(m.openWeb(5) == session, "pending edit changed running workspace")
	m.editAPI()
	m.require(m.field("endpoint").Value == draft, "web access discarded draft")
	m.press("cancel")
	m.customHome()
	m.stop()
	m.launchEntry("workspace-window")
	m.launchEntry("workspace-browser")
	m.capture(m.main, "stopped")
	m.requireCatalogOnly()
	report["isolated_native_app_window"] = "passed"
	report["runtime_revision_migration"] = "passed"
	report["fresh_browser_handoffs"] = 5
	report["same_daemon"] = "passed"
	report["projects"] = "passed"
	report["inference_requests"] = 0
	report["model_draft_preserved"] = "passed"
	report["stop"] = "passed"
}
