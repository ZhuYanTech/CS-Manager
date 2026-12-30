package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstall160BundledOfflineMac(t *testing.T) {
	assets, err := filepath.Abs("npm/assets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(assets, "runtime")); os.IsNotExist(err) {
		t.Skip("requires the bundled runtime parts")
	}
	t.Setenv("CS_MANAGER_ASSETS", assets)
	archive, app := offlineFixture(t)
	if err := os.WriteFile(archive, []byte("corrupt offline fallback"), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := localInstallState(app)
	if err != nil || !state.Available || state.Latest != scienceVersion || state.DetectedPath != "" {
		t.Fatal(state, err)
	}
	last := 0
	_, err = installPinned(t.Context(), app, state, func(p int, message string) {
		if p < last || p > 100 || message == "" {
			t.Fatalf("invalid progress %d after %d %q", p, last, message)
		}
		last = p
	})
	if err != nil || last != 100 {
		t.Fatal(last, err)
	}
	id, err := identifyApp(app)
	if err != nil || id != pinnedSource() {
		t.Fatal(id, err)
	}
	if active, err := appRunning(app); err != nil || active {
		t.Fatal("unexpected launch", err)
	}
	if _, err := installPinned(t.Context(), app, updateState{DetectedPath: app, Installed: id}, nil); err == nil {
		t.Fatal("reinstalled the same version")
	}
}

func TestInstall160RejectDowngradeAndUnknownPublisher(t *testing.T) {
	for _, item := range []struct {
		id   appIdentity
		want bool
	}{
		{appIdentity{Version: "0.1.75", Official: true}, true},
		{appIdentity{Version: "0.1.75"}, false},
		{appIdentity{Version: "0.1.77", Official: true}, false},
		{pinnedSource(), false},
	} {
		s := updateState{DetectedPath: "/Applications/Claude Science.app", Installed: item.id}
		s.setLatestMacRelease(scienceVersion)
		if s.Available != item.want {
			t.Fatalf("%+v: available=%t", item.id, s.Available)
		}
	}
}
