package linuxworkspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testFiles(cli []byte) map[string][]byte {
	return map[string][]byte{
		executable: cli, "local-instance.json": []byte("{}"),
		"release-bootstrap.cjs": []byte("bootstrap"), "local-runtime.cjs": []byte("adapter"),
		"local-web-dist/assets/index.js": []byte("index"),
	}
}

func TestPublishVerifiedRuntime(t *testing.T) {
	for _, test := range []struct {
		path   string
		change func(string) error
	}{
		{executable, func(p string) error { return os.Chmod(p, 0600) }},
		{"local-instance.json", func(p string) error { return os.Chmod(p, 0644) }},
		{"local-runtime.cjs", func(p string) error { return os.WriteFile(p, []byte("changed"), 0600) }},
		{"local-web-dist/assets/index.js", os.Remove},
		{"new-link", func(p string) error { return os.Symlink("local-instance.json", p) }},
		{receipt, func(p string) error { return os.WriteFile(p, nil, 0600) }},
	} {
		t.Run(test.path, func(t *testing.T) {
			s := &Session{runtime: filepath.Join(t.TempDir(), "runtime")}
			files := testFiles([]byte("test only"))
			for range 2 {
				if err := s.publish(t.Context(), files); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := verify(s.runtime); err != nil || got != payloadDigest(files) {
				t.Fatal("invalid receipt", err)
			}
			if err := test.change(filepath.Join(s.runtime, test.path)); err != nil {
				t.Fatal(err)
			}
			if err := s.publish(t.Context(), files); !errors.Is(err, errPayload) {
				t.Fatal("accepted modified runtime", err)
			}
		})
	}
}

func TestPrivateHome(t *testing.T) {
	s := &Session{home: t.TempDir()}
	if err := s.prepareHome(); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(s.home, ".claude-science")
	cfg := filepath.Join(data, "config.toml")
	const saved = "port = 3426\n"
	if err := os.WriteFile(cfg, []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareHome(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(cfg); err != nil || string(b) != saved {
		t.Fatal("existing configuration lost")
	}
	if err := os.WriteFile(filepath.Join(data, "operon-cli.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareHome(); err == nil {
		t.Fatal("missing original key accepted")
	}
	if err := os.Symlink(cfg, filepath.Join(data, "encryption.key")); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareHome(); !errors.Is(err, errStorage) {
		t.Fatal("symlinked key accepted")
	}
}

func TestHomeGuards(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(string) error
	}{
		{"marker", func(p string) error {
			return os.WriteFile(filepath.Join(p, ".cs-manager-escape-home"), []byte("other"), 0600)
		}},
		{"linked data", func(p string) error { return os.Symlink(t.TempDir(), filepath.Join(p, ".claude-science")) }},
		{"public config", func(p string) error { return os.Chmod(filepath.Join(p, "config"), 0755) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &Session{home: t.TempDir()}
			if err := privateDir(filepath.Join(s.home, "config")); err != nil {
				t.Fatal(err)
			}
			if err := test.change(s.home); err != nil {
				t.Fatal(err)
			}
			if err := s.prepareHome(); !errors.Is(err, errStorage) {
				t.Fatal("unsafe home accepted", err)
			}
		})
	}
}

func TestRejectUnknownSource(t *testing.T) {
	s := &Session{home: t.TempDir()}
	path := filepath.Join(s.home, "not-official")
	if err := os.WriteFile(path, []byte("not a release"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.payload(path, "gpt-5", fakeNonce, []byte("bootstrap"), []byte("adapter")); err == nil {
		t.Fatal("unknown CLI accepted")
	}
}
