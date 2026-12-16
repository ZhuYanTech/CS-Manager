//go:build darwin

package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLocalWorkspaceShowsActionsForCurrentModelCatalog(t *testing.T) {
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedEscapeSourceIdentity(), DetectedPath: "/Applications/Claude Science.app"}, workspaceMode: localWorkspaceMode, escape: escapePrefs{Base: "http://127.0.0.1:3425"}}
	screen := ui.NewTester(w.view, 690, 480)
	check := func(label string, enabled bool) {
		t.Helper()
		b, ok := screen.AccessByRole(ui.RoleButton, label)
		if !ok || b.Offscreen || b.Disabled == enabled {
			t.Errorf("button %q: found=%t disabled=%t, want enabled=%t", label, ok, b.Disabled, enabled)
		}
	}
	check("获取模型", true)
	check("启动 APP", false)
	check("启动网页端", false)
	check("选择应用…", true)
	w.escapeCatalogBase = w.escape.Base
	w.escapeModels = []string{"local-test-model"}
	w.escape.Model = w.escapeModels[0]
	screen.Frame()
	check("启动 APP", true)
	check("启动网页端", true)
	w.escape.Base = "http://127.0.0.1:3426"
	screen.Frame()
	check("启动 APP", false)
	check("启动网页端", false)

}

func TestEscapeSourcePickerSelectsApplicationBundle(t *testing.T) {
	opts := escapeSourceDialogOptions(nil)
	if opts.Directory || opts.TreatPackagesAsDirectories || opts.Multiple || opts.DefaultPath != "/Applications" {
		t.Fatal("picker must select a single file package in /Applications")
	}
	if len(opts.Filters) != 0 {
		t.Fatal("an extension-derived type filter can exclude macOS application bundles")
	}

	const selected = "/Applications/Claude Science.app"
	for _, tc := range []struct {
		name   string
		paths  []string
		err    error
		accept bool
	}{
		{"confirm bundle", []string{selected}, nil, true},
		{"cancel", nil, nil, false},
		{"current directory", []string{"/Applications"}, nil, false},
		{"regular file", []string{"/Applications/Notes.txt"}, nil, false},
		{"inside package", []string{selected + "/Contents"}, nil, false},
		{"dialog error", nil, errors.New("private test detail"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, err := appPickerPath(tc.paths, tc.err)
			if tc.accept != (path == selected) || (err != nil && strings.Contains(err.Error(), "private test detail")) {
				t.Fatalf("unexpected selection: %q, %v", path, err)
			}
		})
	}
}

func TestHomeSwitchesWorkspaceModesInPlace(t *testing.T) {
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedEscapeSourceIdentity(), DetectedPath: "/Applications/Claude Science.app"}, escape: p, escapeSaved: p,
		escapeState: workspaceState{Configured: true, Running: true, Model: p.Model}}
	screen := ui.NewTester(w.view, 850, 640)
	if err := screen.Click(localWorkspace); err != nil || w.page != homePage || w.workspaceMode != localWorkspaceMode {
		t.Fatalf("select local API: %v", err)
	}
	for _, label := range []string{"启动 APP", "停止后台"} {
		b, found := screen.AccessByRole(ui.RoleButton, label)
		if !found || b.Disabled {
			t.Fatalf("missing local action %q", label)
		}
	}
	if err := screen.Click("停止后台"); err != nil {
		t.Fatal(err)
	}
	screen.Key(0, ui.KeyEscape)
	if w.confirm != "" {
		t.Fatal("Escape did not dismiss stop alert")
	}
	if err := screen.Click(officialWorkspace); err != nil || w.confirm != "" || w.workspaceMode != officialWorkspaceMode {
		t.Fatalf("switch to official: %v", err)
	}
}

func TestSavedWorkspaceKeepsControlsReachableAtMinimumSize(t *testing.T) {
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedEscapeSourceIdentity(), DetectedPath: "/Applications/Claude Science.app"}, workspaceMode: localWorkspaceMode, escape: p, escapeSaved: p,
		escapeState: workspaceState{Configured: true, Running: true, Model: p.Model}}
	screen := ui.NewTester(w.view, 690, 480)
	screen.SetDark(true)
	if !screen.HasText("服务地址") || !screen.HasText("API Key") || !screen.HasText("本机版本") {
		t.Fatal("saved connection fields must remain visible")
	}
	w.escape.Base = "http://127.0.0.1:3426"
	screen.Frame()
	if b, ok := screen.AccessByRole(ui.RoleButton, "启动 APP"); !ok || !b.Disabled {
		t.Fatal("cannot open changed settings while the saved backend runs")
	}
	if err := screen.Click("停止后台"); err != nil {
		t.Fatal(err)
	}
	if err := screen.Click("取消"); err != nil || w.confirm != "" {
		t.Fatalf("cancel stop at minimum size: %v", err)
	}
}

func TestWorkspaceEndpointMatchesRuntimeContract(t *testing.T) {
	for input, want := range map[string]string{
		"localhost:03425/v1/": "http://127.0.0.1:3425",
		"http://[::1]:080/":   "http://[::1]",
		"http://127.0.0.1":    "http://127.0.0.1",
	} {
		if got, err := canonicalEscapeBase(input); got != want || err != nil {
			t.Errorf("canonicalEscapeBase(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"http://127.0.0.2:3425", "http://[::1]:000", "http://127.0.0.1:3425?"} {
		if _, err := canonicalEscapeBase(input); err == nil {
			t.Errorf("accepted invalid endpoint %q", input)
		}
	}
}

func TestEscapeRequiresCurrentRuntimeForReuse(t *testing.T) {
	p := escapePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	source := pinnedEscapeSourceIdentity()
	r := escapeBuildReceipt{Base: p.Base, Model: p.Model, Source: source}
	if r.matchesWorkspace(p, source) {
		t.Fatal("candidate built before local model routing should be rebuilt")
	}
	r.Runtime = escapeRuntimeRevision
	if !r.matchesWorkspace(p, source) {
		t.Fatal("verified candidate with matching runtime and settings should be reused")
	}
}

func TestEscapeBuilderFailureMessages(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{`{"error":{"stage":"messages","code":"tool_limit"}}`, "工具调用轮耗尽了 1024"},
		{`{"error":{"stage":"messages","code":"reply_limit"}}`, "工具结果回复轮耗尽了 1024"},
		{`{"error":{"stage":"catalog","code":"connection"}}`, "检查回环服务"},
		{`{"error":{"stage":"messages","code":"http","http_status":429}}`, "HTTP 429"},
		{`{"error":{"stage":"build","code":"node_missing"}}`, "找不到 node"},
		{`{"error":{"stage":"smoke","code":"private test detail"}}`, "隔离验证失败"},
		{`private test detail`, "未返回可识别的阶段信息"},
	} {
		got := escapeBuilderFailure([]byte(tc.output)).Error()
		if !strings.Contains(got, tc.want) || strings.Contains(got, "private test detail") {
			t.Fatalf("unexpected diagnostic %q, want %q", got, tc.want)
		}
	}
}

func TestEscapeBuilderOutputIsBounded(t *testing.T) {
	out := limitedOutput(4)
	// Hide the reader's WriteTo method to exercise io.Copy's destination path.
	source := struct{ io.Reader }{strings.NewReader("12345678")}
	if n, err := io.Copy(out, source); err != nil || n != 8 || out.data.String() != "1234" {
		t.Fatalf("copy returned %d, %v; retained %d bytes", n, err, out.data.Len())
	}
}

func TestEscapeBindsLegacyModelToPreviousCandidate(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".claude-science")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "cs-local-model.json")
	previous := escapeBuildReceipt{Base: "http://127.0.0.1:40001", Model: "original"}
	if err := bindLegacyEscapeModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"model":"workspace-selection","effort":"high"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyEscapeModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyEscapeModel(home, escapeBuildReceipt{Base: "http://127.0.0.1:40002", Model: "replacement"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]string
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	if state["model"] != "workspace-selection" || state["effort"] != "high" ||
		state["configuredOrigin"] != previous.Base || state["configuredModel"] != previous.Model {
		t.Fatalf("unexpected model migration: %+v", state)
	}
}

func TestEscapeReceiptRecognizesOnlyKnownBuildVersions(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Claude Science.app")
	for _, tc := range []struct {
		name, candidateVersion string
		source                 appIdentity
		ok                     bool
	}{
		{"current", escapePinnedVersion, pinnedEscapeSourceIdentity(), true},
		{"legacy for status and stop", "0.1.75", legacyEscapeSource, true},
		{"mixed", "0.1.75", pinnedEscapeSourceIdentity(), false},
		{"unreviewed", "0.1.77", appIdentity{Version: "0.1.77", CDHash: escapePinnedCDHash, Official: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := escapeBuildReceipt{Schema: 1, Base: "http://127.0.0.1:4321", Model: "local-model", Source: tc.source,
				Candidate: appIdentity{Version: tc.candidateVersion, CDHash: strings.Repeat("c", 40)},
				CLI:       strings.Repeat("a", 64), ASAR: strings.Repeat("b", 64)}
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(escapeReceiptPath(app), b, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readEscapeReceipt(app); (err == nil) != tc.ok {
				t.Fatalf("receipt accepted=%t, want %t: %v", err == nil, tc.ok, err)
			}
		})
	}
}
