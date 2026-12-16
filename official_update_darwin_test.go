package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionsSortNumerically(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"0.1.76", "0.1.75", 1}, {"0.1.9", "0.1.10", -1}, {"1.2", "1.2.0", 0}, {"2.0.0", "1.99.99", 1}} {
		n, e := compareVersions(tc.a, tc.b)
		if e != nil || n != tc.want {
			t.Fatalf("%s vs %s = %d, %v", tc.a, tc.b, n, e)
		}
	}
	if _, err := compareVersions("dev", "1.0"); err == nil {
		t.Fatal("accepted invalid version")
	}
}
func TestOfficialFeedSelectsCurrentAndRejectsForeignURL(t *testing.T) {
	asset := releaseBase + "abcd/Claude-Science-Desktop-darwin-arm64.zip"
	feed := fmt.Sprintf(`{"currentRelease":"0.1.76","releases":[{"version":"0.1.75"},{"version":"0.1.76","updateTo":{"version":"0.1.76","url":%q}}]}`, asset)
	r, err := parseFeed([]byte(feed))
	if err != nil || r.URL != asset {
		t.Fatal(r, err)
	}
	for _, bad := range []string{"https://example.com/app.zip", releaseBase + "../Claude-Science-Desktop-darwin-arm64.zip", asset + "?test=1"} {
		if _, err := parseFeed([]byte(strings.ReplaceAll(feed, asset, bad))); err == nil {
			t.Fatal("accepted invalid release URL")
		}
	}
}

func TestBackupDiscoveryRequiresMatchingReceiptAndApp(t *testing.T) {
	root := filepath.Join(t.TempDir(), "backups")
	dir := filepath.Join(root, "1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	before := appIdentity{Version: "1.0", CDHash: "old"}
	now := appIdentity{Version: "1.1", CDHash: "current", Official: true}
	b, err := json.Marshal(exchangeReceipt{Before: before, After: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := matchingBackup(root, "Claude Science.app", now, false); err == nil {
		t.Fatal("missing backup offered")
	}
	if err := os.Mkdir(filepath.Join(dir, "Claude Science.app"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := matchingBackup(root, "Claude Science.app", before, false); err == nil {
		t.Fatal("unrelated backup offered")
	}
	if _, id, err := matchingBackup(root, "Claude Science.app", now, false); err != nil || id != before {
		t.Fatal(id, err)
	}
	if _, _, err := matchingBackup(root, "Claude Science.app", now, true); err == nil {
		t.Fatal("restore must verify the actual backup")
	}
}

// Opt-in installation rehearsal, confined to a temporary copy of an official application.
func TestOfficialUpdateAndRestore(t *testing.T) {
	if archive := os.Getenv("CS_TEST_SIGNED_ARCHIVE"); archive != "" {
		original := releaseHTTP.Transport
		releaseHTTP.Transport = cachedMacArchive(archive)
		defer func() { releaseHTTP.Transport = original }()
		t.Log("using live feed plus locally archived signed application")
	}
	old := os.Getenv("CS_TEST_OFFICIAL_UPGRADE_FROM")
	if old == "" {
		t.Skip("requires a signed old release and access to the official feed")
	}
	oldID, err := identifyApp(old)
	if err != nil || !oldID.Official {
		t.Fatalf("old release: %v", err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "Claude Science.app")
	if err := exec.Command("/usr/bin/ditto", old, app).Run(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := checkOfficial(ctx, app)
	if err != nil || s.Running || !s.Available {
		t.Fatal(s, err)
	}
	backup, err := installOfficial(ctx, app, s.Latest)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := identifyApp(backup)
	if err != nil || prior != oldID {
		t.Fatal(prior, err)
	}
	now, err := identifyApp(app)
	if err != nil || now.Version != s.Latest || !now.Official {
		t.Fatal(now, err)
	}
	if _, err := installOfficial(ctx, app, s.Latest); err == nil {
		t.Fatal("offered reinstall")
	}
	other := filepath.Join(dir, "Other.app")
	if err := exec.Command("/usr/bin/ditto", app, other).Run(); err != nil {
		t.Fatal(err)
	}
	if copyID, err := identifyApp(other); err != nil || copyID != now {
		t.Fatal("copy does not match")
	}
	if _, err := restoreOfficial(other); err == nil {
		t.Fatal("rollback crossed application paths")
	}
	t.Log("prevented restore of same version from a different app path")
	v, err := restoreOfficial(app)
	if err != nil || v != oldID.Version {
		t.Fatal(v, err)
	}
	restored, err := identifyApp(app)
	if err != nil || restored != oldID {
		t.Fatal(restored, err)
	}
	t.Logf("%s -> %s -> %s, original signing fingerprint restored", oldID.Version, now.Version, v)
}
