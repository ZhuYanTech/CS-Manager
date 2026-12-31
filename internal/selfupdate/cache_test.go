package selfupdate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagerNPMPackageName(t *testing.T) {
	data, err := os.ReadFile("../../npm/package.json")
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct{ Name string }
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatal(err)
	}
	if pkg.Name != PackageName {
		t.Fatalf("npm/package.json names %q, updater targets %q", pkg.Name, PackageName)
	}
}

func TestPruneOnlyOlderOwnedManagerCaches(t *testing.T) {
	for _, bin := range []string{filepath.Join("CS Manager.app", "Contents", "MacOS", "CS Manager"), "cs-manager-win32-x64.exe"} {
		root := t.TempDir()
		cache := func(version string) string {
			dir := filepath.Join(root, version+"-"+strings.Repeat("a", 64))
			path := filepath.Join(dir, bin)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0700); err != nil {
				t.Fatal(err)
			}
			return dir
		}
		current, newer, old, unrelated := cache("1.6.0"), cache("1.6.1"), cache("1.5.6"), cache("1.4.0")
		if err := os.WriteFile(filepath.Join(unrelated, "manual-copy"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		pruneCache(root, filepath.Join(root, "standalone", bin), bin, "1.6.0")
		if _, err := os.Stat(old); err != nil {
			t.Fatal("unmanaged launch removed caches")
		}
		pruneCache(root, filepath.Join(current, bin), bin, "1.6.0")
		if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("old version not cleaned")
		}
		for _, keep := range []string{current, newer, unrelated} {
			if _, err := os.Stat(keep); err != nil {
				t.Fatalf("removed %v: %v", keep, err)
			}
		}
	}
}
