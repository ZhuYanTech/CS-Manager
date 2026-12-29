package chatgpt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBundle(t *testing.T, rel string) (string, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "ChatGPT.app")
	cli := filepath.Join(app, rel)
	if err := os.MkdirAll(filepath.Dir(cli), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli, []byte("not a signed executable"), 0700); err != nil {
		t.Fatal(err)
	}
	return app, cli
}

func TestFindSigned(t *testing.T) {
	app, cli := fakeBundle(t, bundledCLI)
	old, oldCLI := fakeBundle(t, legacyCLI)
	seen := map[string]int{}
	verify := func(ctx context.Context, path, req string) bool {
		seen[path]++
		if !strings.Contains(req, `anchor apple generic`) || !strings.Contains(req, `certificate leaf[subject.OU] = "2DC432GLL2"`) {
			t.Errorf("invalid signing requirement: %s", req)
		}
		switch path {
		case app, old:
			return strings.Contains(req, `identifier "com.openai.codex"`)
		case cli:
			return strings.Contains(req, `identifier "codex"`) && strings.Contains(req, `info[CFBundleIdentifier] = "com.openai.codex.cli"`)
		case oldCLI:
			return false
		default:
			t.Fatalf("unexpected executable checked: %q", path)
			return false
		}
	}
	got, err := findSigned(t.Context(), []string{old, old, app}, verify)
	if err != nil || got != cli || seen[old] != 1 || seen[oldCLI] != 1 || seen[app] != 1 || seen[cli] != 1 {
		t.Fatalf("found %q, %v; checks %v", got, err, seen)
	}
	if got, err := findSigned(t.Context(), []string{app}, verifySignature); !errors.Is(err, ErrUnverified) || got != "" {
		t.Fatalf("accepted unsigned app: %q, %v", got, err)
	}
}

func TestRejectUnsafeInstallations(t *testing.T) {
	verify := func(ctx context.Context, path, req string) bool {
		if filepath.Ext(path) != ".app" {
			t.Fatalf("unsafe target reached signature check: %s", path)
		}
		return true
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := findSigned(ctx, []string{"ChatGPT.app"}, verify); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ignored := []string{"ChatGPT.app", "/a/../ChatGPT.app", "/a/.hidden/Codex.app", "/x.app/ChatGPT.app"}
	if _, err := findSigned(t.Context(), ignored, verify); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("invalid path should be ignored: %v", err)
	}
	app, cli := fakeBundle(t, bundledCLI)
	if err := os.Chmod(cli, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := findSigned(t.Context(), []string{app}, verify); !errors.Is(err, ErrUnverified) {
		t.Fatalf("non-executable: %v", err)
	}
	_, outside := fakeBundle(t, legacyCLI)
	if err := os.Symlink(outside, filepath.Join(app, legacyCLI)); err != nil {
		t.Fatal(err)
	}
	if _, err := findSigned(t.Context(), []string{app}, verify); !errors.Is(err, ErrUnverified) {
		t.Fatalf("executable outside bundle: %v", err)
	}
}

func TestInstalledChatGPT(t *testing.T) {
	if os.Getenv("CS_TEST_CHATGPT_INSTALL") != "1" {
		t.Skip("set CS_TEST_CHATGPT_INSTALL=1 to verify the installed app")
	}
	cli, err := Find(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verified %s", cli)
}
