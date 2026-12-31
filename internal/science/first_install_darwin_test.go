package science

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestFirstOfficialInstall(t *testing.T) {
	if os.Getenv("CS_TEST_FRESH_INSTALL") != "1" {
		t.Skip("requires live official release")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "Claude Science.app")
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	s, err := CheckOfficial(ctx, app)
	if err != nil || !s.Available || s.Installed.Version != "" {
		t.Fatal(s, err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(app); err == nil {
			if err := localInstanceAction(ctx, app, "stop"); err != nil {
				t.Error(err)
			}
		}
	})
	if err := localInstanceAction(ctx, app, "start"); err != nil {
		t.Fatal(err)
	}
	s, err = CheckMacInstallation(ctx, app)
	if err != nil || !s.Installed.Official || s.LocalRunning == nil || !*s.LocalRunning {
		t.Fatal(s, err)
	}
	t.Log("Installed and started signed official release", s.Installed.Version)
}

// Test-only alternate transport for a local copy of the signed archive.
// Feed lookup, URL validation, extraction, publisher and version checks stay live.
type cachedMacArchive string

func (file cachedMacArchive) RoundTrip(req *http.Request) (*http.Response, error) {
	if !trustedAsset(req.URL.String()) {
		return http.DefaultTransport.RoundTrip(req)
	}
	f, err := os.Open(string(file))
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: f, Header: make(http.Header), Request: req}, nil
}

func TestInstallOnlyFromEmptyDirectory(t *testing.T) {
	if os.Getenv("CS_TEST_INSTALL_ONLY") != "1" {
		t.Skip("requires access to the live macOS release feed")
	}
	if archive := os.Getenv("CS_TEST_SIGNED_ARCHIVE"); archive != "" {
		original := releaseHTTP.Transport
		releaseHTTP.Transport = cachedMacArchive(archive)
		defer func() { releaseHTTP.Transport = original }()
		t.Log("using locally archived signed application and live release feed")
	}
	source, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(source, "Claude Science.app")
	ctx := context.Background()
	before, err := CheckOfficial(ctx, app)
	if err != nil || !before.Available || before.DetectedPath != "" {
		t.Fatal("no first install offer", err)
	}
	if _, err := InstallMacRelease(ctx, app, before.Latest, true); err != nil {
		t.Fatal(err)
	}
	id, err := IdentifyApp(app)
	if err != nil || !id.Official || id.Version != before.Latest {
		t.Fatal("installed app failed publisher or version check", err)
	}
	if _, err := BundledCLI(app); err != nil {
		t.Fatal(err)
	}
	if active, err := AppRunning(app); err != nil || active {
		t.Fatal("install must not start an instance")
	}
	t.Log("verified first install in a temporary directory", id.Version)
}

func TestLocalLaunchPreservesExistingInvalidBundle(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Claude Science.app")
	if err := os.Mkdir(app, 0700); err != nil {
		t.Fatal(err)
	}
	if err := localInstanceAction(t.Context(), app, "launch-local"); err == nil {
		t.Fatal("unverified app launched")
	}
	files, err := os.ReadDir(filepath.Dir(app))
	if err != nil || len(files) != 1 || files[0].Name() != "Claude Science.app" {
		t.Fatalf("unexpected install attempt: %v, %v", files, err)
	}
}
