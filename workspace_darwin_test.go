//go:build darwin

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/unix"
)

func TestLocalWorkspaceShowsActionsForCurrentModelCatalog(t *testing.T) {
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedSource(), DetectedPath: "/Applications/Claude Science.app"}, workspaceMode: localWorkspaceMode, draft: workspacePrefs{Base: "http://127.0.0.1:3425"}}
	screen := ui.NewTester(w.view, 690, 480)
	check := func(label string, enabled bool) {
		t.Helper()
		b, ok := screen.AccessByRole(ui.RoleButton, label)
		if !ok || b.Offscreen || b.Disabled == enabled {
			t.Errorf("button %q: found=%t disabled=%t, want enabled=%t", label, ok, b.Disabled, enabled)
		}
	}
	assertNoChat(t, screen)
	check("前往设置", true)
	clickControl(t, screen, ui.RoleButton, "前往设置")
	if !screen.HasText("模型配置") || screen.HasText("安装管理") || screen.HasText("本机服务") {
		t.Fatal("expected single settings page", screen.Texts())
	}
	clickControl(t, screen, ui.RoleRadio, "自定义模式")
	check("启动 APP", false)
	check("启动网页端", false)
	w.catalogBase = w.draft.Base
	w.catalogModels = []string{"local-test-model"}
	w.draft.Model = w.catalogModels[0]
	screen.Frame()
	check("启动 APP", true)
	check("启动网页端", true)
	w.draft.Base = "http://127.0.0.1:3426"
	screen.Frame()
	check("启动 APP", false)
	check("启动网页端", false)
}

func TestWorkspaceSourcePickerSelectsApplicationBundle(t *testing.T) {
	opts := appDialogOptions(nil)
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
	p := workspacePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedSource(), DetectedPath: "/Applications/Claude Science.app"}, draft: p, saved: p,
		workspace: workspaceState{Configured: true, Running: true, Model: p.Model}}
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
	p := workspacePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	w := window{page: homePage, ready: true, state: updateState{Installed: pinnedSource(), DetectedPath: "/Applications/Claude Science.app"}, workspaceMode: localWorkspaceMode, draft: p, saved: p,
		workspace: workspaceState{Configured: true, Running: true, Model: p.Model}}
	screen := legacyConnectionTester(&w)
	screen.SetDark(true)
	field, ok := screen.AccessByRole(ui.RoleTextField, "模型 ID")
	if !ok || field.Value != p.Model || field.Offscreen || !screen.HasText("Base URL") || !screen.HasText("API Key") {
		t.Fatal("saved connection fields must remain visible", field, screen.Texts())
	}
	screen = ui.NewTester(w.view, 690, 480)
	screen.SetDark(true)
	w.draft.Base = "http://127.0.0.1:3426"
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
		if got, err := workspaceOrigin(input); got != want || err != nil {
			t.Errorf("workspaceOrigin(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"http://127.0.0.2:3425", "http://[::1]:000", "http://127.0.0.1:3425?"} {
		if _, err := workspaceOrigin(input); err == nil {
			t.Errorf("accepted invalid endpoint %q", input)
		}
	}
}

func TestWorkspaceDownloadOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"http://localhost:4321/?nonce=private":      "http://localhost:4321",
		"HTTP://LOCALHOST:80":                       "http://localhost",
		"https://[::1]:443/artifact%20name?q=a%2Fb": "https://[::1]",
		"http://127.0.0.1:4321/files/name":          "http://127.0.0.1:4321",
		"blob:http://localhost:4321/artifact":       "http://localhost:4321",
	} {
		if got := workspaceDownloadOrigin(input); got != want {
			t.Errorf("origin(%q) = %q, want %q", input, got, want)
		}
	}
	for _, input := range []string{"", "/relative", "//localhost/file", "file:///tmp/x", "blob:https://example.test/file", "data:text/plain,test",
		"http://example.test", "http://localhost.example.test", "http://127.0.0.2", "http://[::2]", "http://::1",
		"http://[localhost]", "http://localhost:", "http://localhost:0", "http://localhost:65536", "http://localhost:abc",
		"http://u:p@localhost", "http://@localhost", "http://localhost/\\bad", "http://localhost/file name", "http://localhost/%xz", "http://localhost/?bad=%"} {
		if got := workspaceDownloadOrigin(input); got != "" {
			t.Errorf("accepted invalid download URL %q", input)
		}
	}
}

func TestOfficialWorkspaceExternalURL(t *testing.T) {
	for _, input := range []string{
		"https://claude.ai/oauth/authorize?code=true",
		"https://platform.claude.com/oauth/authorize",
		"https://console.anthropic.com/oauth/code/callback?app=claude-science",
	} {
		if !officialWorkspaceExternalURL(input) {
			t.Errorf("rejected official sign-in URL %q", input)
		}
	}
	for _, input := range []string{
		"http://claude.ai/oauth/authorize", "https://example.com/", "https://claude.ai.evil.test/",
		"https://user@claude.ai/", "https://claude.ai:444/", "javascript:alert(1)", "not a URL",
	} {
		if officialWorkspaceExternalURL(input) {
			t.Errorf("accepted external URL %q", input)
		}
	}
}

func TestWorkspaceDownloadCallbacks(t *testing.T) {
	dir, staging := t.TempDir(), t.TempDir()
	first := filepath.Join(dir, "result.txt")
	if err := os.WriteFile(first, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	var revealed []string
	failures, unsupported := 0, 0
	updates := make(chan func(), 1)
	d := workspaceDownloads{manager: new(window), link: os.Link, origin: "http://localhost:4321", downloads: dir, staging: staging,
		pending: make(map[string]string), reserved: make(map[string]bool),
		reveal: func(path string) { revealed = append(revealed, path) }, failed: func() { failures++ },
		unsupported: func() { unsupported++ }, post: func(done func()) { updates <- done }}
	url := d.origin + "/artifact?nonce=private"
	start := func(raw, path string, allow bool) string {
		t.Helper()
		e := mygo.DownloadEvent{URL: raw, Path: path, SuggestedName: "result.txt"}
		before := failures + unsupported
		d.start(&e)
		if e.DefaultPrevented() == allow || (failures+unsupported == before) != allow {
			t.Fatalf("unexpected decision or feedback: allowed=%t, expected=%t", !e.DefaultPrevented(), allow)
		}
		return e.Path
	}
	for _, raw := range []string{"https://localhost:4321/file", "http://localhost:4322/file", "http://127.0.0.1:4321/file", "https://example.test/"} {
		start(raw, first, false)
	}
	start(url, first, false)
	start("blob:"+url, "", false)
	start("blob:"+url, filepath.Join(dir, "..", "outside"), false)
	start("blob:"+url, filepath.Join(dir, strings.Repeat("x", 300)), false)
	stage1 := start("blob:"+url, first, true)
	stage2 := start("blob:"+url, first, true)
	if stage1 == stage2 || filepath.Dir(stage1) != staging || filepath.Dir(stage2) != staging {
		t.Fatal("downloads did not get private unique staging paths")
	}
	if err := os.WriteFile(stage1, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stage2, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	d.done(&mygo.Download{URL: url, Path: stage2, Err: errors.New(url)})
	d.done(&mygo.Download{URL: url, Path: stage1})
	waitForDownloadEvent(t, updates)()
	if failures != 4 || unsupported != 5 || len(revealed) != 1 || filepath.Base(revealed[0]) != "result (2).txt" || len(d.pending) != 0 {
		t.Fatalf("unexpected result: failures=%d unsupported=%d revealed=%v pending=%v", failures, unsupported, revealed, d.pending)
	}
	if got, err := os.ReadFile(first); err != nil || string(got) != "existing" {
		t.Fatal("existing file was replaced")
	}
	if got, err := os.ReadFile(revealed[0]); err != nil || string(got) != "one" {
		t.Fatal("published bytes differ")
	}
}

func waitForDownloadEvent[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for download worker")
		var zero T
		return zero
	}
}

func TestWorkspaceDownloadCloseDuringPublication(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "artifact.txt")
	missing := filepath.Join(dir, "missing", "artifact.txt")
	w := new(window)
	updates := make(chan func(), 2)
	started := make(chan struct{}, 2)
	releaseSuccess, releaseFailure := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		for _, release := range []chan struct{}{releaseSuccess, releaseFailure} {
			select {
			case <-release:
			default:
				close(release)
			}
		}
	})
	var revealed []string
	failures := 0
	d := workspaceDownloads{
		manager: w, origin: "http://localhost:4321", downloads: dir,
		pending: make(map[string]string), reserved: make(map[string]bool),
		link: func(stage, target string) error {
			started <- struct{}{}
			if target == missing {
				<-releaseFailure
			} else {
				<-releaseSuccess
			}
			return os.Link(stage, target)
		},
		reveal: func(path string) { revealed = append(revealed, path) },
		failed: func() { failures++ }, post: func(update func()) { updates <- update },
	}
	start := func(destination string) string {
		t.Helper()
		e := mygo.DownloadEvent{URL: "blob:" + d.origin + "/artifact", Path: destination}
		d.start(&e)
		if e.DefaultPrevented() {
			t.Fatal("download was rejected")
		}
		if err := os.WriteFile(e.Path, []byte("artifact"), 0600); err != nil {
			t.Fatal(err)
		}
		return e.Path
	}
	absent := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %q to be removed, got %v", path, err)
		}
	}
	checkArtifact := func(path string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != "artifact" {
			t.Fatalf("artifact %q: got %q, %v", path, data, err)
		}
	}

	success := start(first)
	failure := start(missing)
	if w.blocksClose() {
		t.Fatal("pending WebKit downloads blocked quit")
	}
	d.done(&mygo.Download{Path: success})
	d.done(&mygo.Download{Path: failure})
	waitForDownloadEvent(t, started)
	waitForDownloadEvent(t, started)
	if !w.blocksClose() {
		t.Fatal("publishing workers did not block quit")
	}
	pending := start(first)
	if got := d.pending[pending]; got != numberedDownloadPath(first, 2) {
		t.Fatalf("download reused a publishing worker's destination: %q", got)
	}

	d.close()
	d.done(&mygo.Download{Path: pending})
	late := mygo.DownloadEvent{URL: "blob:" + d.origin + "/late", Path: first}
	d.start(&late)
	if !late.DefaultPrevented() {
		t.Fatal("closed workspace accepted a new download")
	}
	absent(pending)
	absent(first)
	checkArtifact(success)
	checkArtifact(failure)
	if len(d.pending) != 0 || len(d.reserved) != 2 || !w.blocksClose() {
		t.Fatal("workspace close did not preserve only the publishing jobs")
	}

	close(releaseSuccess)
	waitForDownloadEvent(t, updates)()
	checkArtifact(first)
	checkArtifact(failure)
	absent(success)
	if !w.blocksClose() || d.reserved[first] || !d.reserved[missing] {
		t.Fatal("successful publication did not release only its own job")
	}

	close(releaseFailure)
	finish := waitForDownloadEvent(t, updates)
	absent(failure)
	absent(missing)
	if !w.blocksClose() {
		t.Fatal("quit was allowed before closed staging could be cleaned up")
	}
	finish()
	absent(d.staging)
	if w.blocksClose() || len(d.reserved) != 0 || failures != 1 || len(revealed) != 1 || revealed[0] != first {
		t.Fatalf("unexpected completion state: quit blocked=%t, reserved=%v, failures=%d, revealed=%v", w.blocksClose(), d.reserved, failures, revealed)
	}
}

func TestWorkspaceDownloadCreatesStagingOnDemand(t *testing.T) {
	dir := t.TempDir()
	d := workspaceDownloads{origin: "http://localhost:4321", downloads: dir,
		pending: make(map[string]string), reserved: make(map[string]bool), reveal: func(string) {}, failed: func() { t.Fatal("download rejected") }}
	e := mygo.DownloadEvent{URL: "blob:http://localhost:4321/artifact", Path: filepath.Join(dir, "artifact.txt")}
	d.start(&e)
	if e.DefaultPrevented() || d.staging == "" || filepath.Dir(d.staging) != dir || filepath.Dir(e.Path) != d.staging {
		t.Fatalf("staging was not created lazily: prevented=%t staging=%q path=%q", e.DefaultPrevented(), d.staging, e.Path)
	}
	d.close()
	if _, err := os.Lstat(d.staging); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging directory was not removed: %v", err)
	}
}

func TestWorkspaceDownloadClosePreservesUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "artifact.part")
	other := filepath.Join(dir, "unrelated.txt")
	for _, name := range []string{stage, other} {
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := workspaceDownloads{staging: dir, pending: map[string]string{stage: "artifact.txt"}}
	d.close()
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending download was not removed: %v", err)
	}
	if data, err := os.ReadFile(other); err != nil || string(data) != "fixture" {
		t.Fatalf("unrelated file changed: %q %v", data, err)
	}
}

func TestWorkspaceDownloadCopiesWithoutHardLinks(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "stage.part")
	destination := filepath.Join(dir, "artifact.txt")
	if err := os.WriteFile(stage, []byte("artifact"), 0640); err != nil {
		t.Fatal(err)
	}
	const quarantine = "0081;fixture;CS Manager;"
	if err := unix.Setxattr(stage, "com.apple.quarantine", []byte(quarantine), 0); err != nil {
		t.Fatal(err)
	}
	d := workspaceDownloads{link: func(_, target string) error {
		if target == destination {
			if err := os.WriteFile(destination, []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return unix.ENOTSUP
	}}
	published, err := d.publish(stage, destination)
	if err != nil || published != numberedDownloadPath(destination, 2) {
		t.Fatalf("copy fallback failed: path=%q err=%v", published, err)
	}
	if data, err := os.ReadFile(destination); err != nil || string(data) != "existing" {
		t.Fatalf("collision was overwritten: %q %v", data, err)
	}
	data, err := os.ReadFile(published)
	if err != nil || string(data) != "artifact" {
		t.Fatalf("published bytes differ: %q %v", data, err)
	}
	if _, err := os.Lstat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file remains: %v", err)
	}
	value := make([]byte, len(quarantine))
	if n, err := unix.Getxattr(published, "com.apple.quarantine", value); err != nil || string(value[:n]) != quarantine {
		t.Fatalf("quarantine was not preserved: %q %v", value[:max(n, 0)], err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".cs-manager-download-") {
			t.Fatalf("temporary download remains: %s", entry.Name())
		}
	}
}

func TestWorkspaceRequiresCurrentRuntimeForReuse(t *testing.T) {
	p := workspacePrefs{Base: "http://127.0.0.1:3425", Model: "test-model"}
	source := pinnedSource()
	r := buildReceipt{Base: p.Base, Model: p.Model, Source: source}
	if r.matchesWorkspace(p, source) {
		t.Fatal("candidate built before local model routing should be rebuilt")
	}
	r.Runtime = 6
	if r.matchesWorkspace(p, source) {
		t.Fatal("legacy script-based candidate should be rebuilt")
	}
	r.Runtime = 7
	w := window{workspaceMode: localWorkspaceMode, draft: p, saved: p,
		state:     updateState{Installed: source, DetectedPath: "/Applications/Claude Science.app"},
		workspace: workspaceState{Running: true, Configured: r.matchesWorkspace(p, source), Model: p.Model}}
	if w.canVisitWorkspace() || w.customLaunchBlock() == "" {
		t.Fatal("both launch entries must require stopping the running revision 7 daemon")
	}
	r.Runtime = runtimeRevision
	if !r.matchesWorkspace(p, source) {
		t.Fatal("verified candidate with matching runtime and settings should be reused")
	}
}

func TestWorkspaceBindsLegacyModelToPreviousCandidate(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".claude-science")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "cs-local-model.json")
	previous := buildReceipt{Base: "http://127.0.0.1:40001", Model: "original"}
	if err := bindLegacyModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"model":"workspace-selection","effort":"high"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyModel(home, previous); err != nil {
		t.Fatal(err)
	}
	if err := bindLegacyModel(home, buildReceipt{Base: "http://127.0.0.1:40002", Model: "replacement"}); err != nil {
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

func TestWorkspaceReceiptRecognizesOnlyKnownBuildVersions(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Claude Science.app")
	for _, tc := range []struct {
		name, candidateVersion string
		source                 appIdentity
		ok                     bool
	}{
		{"current", pinnedVersion, pinnedSource(), true},
		{"legacy for status and stop", "0.1.75", legacySource, true},
		{"mixed", "0.1.75", pinnedSource(), false},
		{"unreviewed", "0.1.77", appIdentity{Version: "0.1.77", CDHash: pinnedCDHash, Official: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := buildReceipt{Schema: 1, Base: "http://127.0.0.1:4321", Model: "local-model", Source: tc.source,
				Candidate: appIdentity{Version: tc.candidateVersion, CDHash: strings.Repeat("c", 40)},
				CLI:       strings.Repeat("a", 64), ASAR: strings.Repeat("b", 64)}
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receiptPath(app), b, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readBuildReceipt(app); (err == nil) != tc.ok {
				t.Fatalf("receipt accepted=%t, want %t: %v", err == nil, tc.ok, err)
			}
		})
	}
}
