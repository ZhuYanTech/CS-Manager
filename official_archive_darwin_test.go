package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the feed is served. The binary must be obtained from the private
// support directory, even if upstream still serves a matching manifest.
type archivedFeed struct {
	t      *testing.T
	status int
	body   string
}

func (f archivedFeed) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.URL.String() != releaseBase+"app-update-darwin-arm64.json" {
		f.t.Fatal("unexpected download attempt")
	}
	if f.status == 0 {
		return nil, errors.New("network unavailable")
	}
	return &http.Response{StatusCode: f.status, Body: io.NopCloser(strings.NewReader(f.body)), Header: make(http.Header), Request: r}, nil
}

func offlineFixture(t *testing.T) (archive, app string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("CFFIXED_USER_HOME", dir)
	support, prev := workspaceSupportDir, releaseHTTP.Transport
	t.Cleanup(func() { workspaceSupportDir = support; releaseHTTP.Transport = prev })
	workspaceSupportDir = defaultSupportDir
	releaseHTTP.Transport = archivedFeed{t: t, status: http.StatusNotFound}
	archive, err = officialArchivePath()
	if err != nil {
		t.Fatal(err)
	}
	if archive != filepath.Join(dir, "Library", "Application Support", "CS Manager", "archives", "0.1.76-806773b6", "Claude-Science-Desktop-darwin-arm64.zip") {
		t.Fatal("unexpected offline archive path")
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0700); err != nil {
		t.Fatal(err)
	}
	return archive, filepath.Join(dir, "Claude Science.app")
}

func TestOfficialArchiveNeverOverridesNewerFeedOrCancellation(t *testing.T) {
	archive, app := offlineFixture(t)
	if _, err := latestRelease(t.Context()); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("not a signed archive"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := latestRelease(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := installMacRelease(t.Context(), app, "", true); err == nil {
		t.Fatal("accepted truncated archive")
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Fatal("corrupt archive installed")
	}
	releaseHTTP.Transport = archivedFeed{t: t, status: 200, body: "{}"}
	if _, err := latestRelease(t.Context()); err == nil || strings.Contains(err.Error(), "归档") {
		t.Fatal("masked bad manifest", err)
	}
	url := releaseBase + "future/" + officialArchiveName
	feed := fmt.Sprintf(`{"currentRelease":"0.1.77","releases":[{"version":"0.1.77","updateTo":{"version":"0.1.77","fromArchive":true,"url":%q}}]}`, url)
	releaseHTTP.Transport = archivedFeed{t: t, status: 200, body: feed}
	r, err := latestRelease(t.Context())
	if err != nil || r.fromArchive || r.Version != "0.1.77" || r.URL != url {
		t.Fatal(r, err)
	}
	r.fromArchive = true
	if err := stageOfficialArchive(t.Context(), r, io.Discard); err == nil {
		t.Fatal("accepted mismatched archive build")
	}
	if _, err := installMacRelease(t.Context(), app, pinnedVersion, true); err == nil {
		t.Fatal("changed version without approval")
	}
}

func TestOfficialArchiveChecksHashAndFileKind(t *testing.T) {
	archive, _ := offlineFixture(t)
	other := archive + ".tmp"
	if err := os.WriteFile(other, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// Match the length while keeping the test fixture sparse.
	if err := os.Truncate(other, officialArchiveSize); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, archive); err != nil {
		t.Fatal(err)
	}
	if err := copyOfficialArchive(t.Context(), io.Discard); err == nil || strings.Contains(err.Error(), "SHA-256") {
		t.Fatal("followed symlink", err)
	}
	if err := os.Rename(other, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := latestRelease(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal("offered corrupt ZIP", err)
	}
}

func TestOfficialArchiveOfflineInstall(t *testing.T) {
	source := os.Getenv("CS_TEST_SIGNED_ARCHIVE")
	if source == "" {
		t.Skip("set CS_TEST_SIGNED_ARCHIVE to the original arm64 ZIP")
	}
	archive, app := offlineFixture(t)
	src, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	if e := dst.Close(); err != nil || e != nil {
		t.Fatal(err, e)
	}
	s, err := checkOfficial(t.Context(), app)
	if err != nil || s.ChannelAvailable || !s.Available || s.Latest != pinnedVersion {
		t.Fatal(s, err)
	}
	s.Installed = appIdentity{Version: "0.1.77", Official: true}
	s.DetectedPath = app
	s.setLatestMacRelease(pinnedVersion)
	if s.Available {
		t.Fatal("offered a downgrade")
	}
	if _, err := installMacRelease(t.Context(), app, "0.1.77", true); err == nil {
		t.Fatal("accepted stale version")
	}
	releaseHTTP.Transport = archivedFeed{t: t}
	if _, err := installMacRelease(t.Context(), app, pinnedVersion, true); err != nil {
		t.Fatal(err)
	}
	if id, err := identifyApp(app); err != nil || id != pinnedSource() {
		t.Fatal(id, err)
	}
	if _, err := installOfficial(t.Context(), app, pinnedVersion); err == nil {
		t.Fatal("replaced official app with same version")
	}
	if running, err := appRunning(app); err != nil || running {
		t.Fatal("unexpected launch", err)
	}
	if err := stageOfficialArchive(t.Context(), officialRelease{Version: pinnedVersion, URL: officialArchiveURL}, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Log("verified arm64 official ZIP, staged installation, version, signature and CDHash without starting app")
}
