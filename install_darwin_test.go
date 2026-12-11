package main

import (
	"context"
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
	s, err := checkOfficial(ctx, app)
	if err != nil || !s.Available || s.Installed.Version != "" {
		t.Fatal(s, err)
	}
	backup, err := installOfficial(ctx, app, s.Latest)
	if err != nil || backup != "" {
		t.Fatal(backup, err)
	}
	id, err := identifyApp(app)
	if err != nil || !id.Official || id.Version != s.Latest {
		t.Fatal(id, err)
	}
	t.Log("Installed signed official release", id.Version)
}
