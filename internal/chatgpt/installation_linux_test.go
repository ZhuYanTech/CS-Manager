package chatgpt

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace/privatepath"
)

func fixtureRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	// testing.T can create this subdirectory as 0775 under umask 0002.
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

// Synthetic ELF fixtures let us exercise discovery without launching a CLI,
// contacting a provider or looking in the machine's actual installation.
func linuxFixture(t *testing.T, filename string) {
	t.Helper()
	machine := elf.EM_X86_64
	if runtime.GOARCH == "arm64" {
		machine = elf.EM_AARCH64
	}
	var h elf.Header64
	copy(h.Ident[:], "\x7fELF\x02\x01\x01")
	h.Type, h.Machine, h.Version = uint16(elf.ET_DYN), uint16(machine), 1
	h.Ehsize, h.Entry, h.Phoff, h.Phentsize, h.Phnum = 64, 120, 64, 56, 1
	p := elf.Prog64{Type: uint32(elf.PT_LOAD), Flags: uint32(elf.PF_X), Filesz: 121, Memsz: 121}
	var b bytes.Buffer
	if err := binary.Write(&b, binary.LittleEndian, h); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(&b, binary.LittleEndian, p); err != nil {
		t.Fatal(err)
	}
	b.WriteByte(0)
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, b.Bytes(), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxStandalone(t *testing.T) {
	root := fixtureRoot(t)
	home := filepath.Join(root, "home", "test user")
	untrusted := filepath.Join(root, "untrusted")
	linuxFixture(t, filepath.Join(untrusted, "codex"))
	t.Setenv("PATH", untrusted)
	t.Setenv("CODEX_HOME", untrusted)
	if _, err := findLinux(t.Context(), root, home); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("considered arbitrary executable on PATH: %v", err)
	}
	pkg := filepath.Join(home, ".codex/packages/standalone")
	current := filepath.Join(pkg, "current")
	release := filepath.Join(pkg, "releases/0.180.0")
	bin := filepath.Join(release, "bin/codex")
	linuxFixture(t, bin)
	if err := os.Symlink(release, current); err != nil {
		t.Fatal(err)
	}
	if got, err := findLinux(t.Context(), root, home); got != bin || err != nil {
		t.Fatal(got, err)
	}
	if err := os.Chmod(release, 0775); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(release)
	if err != nil {
		t.Fatal(err)
	}
	trusted := privatepath.Trusted(release, st)
	t.Logf("0775 installation path has an exclusive local group: %t", trusted)
	if got, err := findLinux(t.Context(), root, home); trusted && (err != nil || got != bin) || !trusted && !errors.Is(err, ErrUnverified) {
		t.Fatalf("wrong handling of 0775 with private group=%v: %v", trusted, err)
	}
	if err := os.Chmod(release, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := findLinux(t.Context(), root, home); !errors.Is(err, ErrUnverified) {
		t.Fatalf("accepted world-writable release: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := findLinux(ctx, root, home); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLinuxNpmInstall(t *testing.T) {
	platform, triple := "codex-linux-x64", "x86_64-unknown-linux-musl"
	if runtime.GOARCH == "arm64" {
		platform, triple = "codex-linux-arm64", "aarch64-unknown-linux-musl"
	}
	for _, layout := range []struct{ prefix, vendor, executable string }{
		{".local", "codex/node_modules/@openai/" + platform, "bin/codex"},
		{".npm-global", platform, "codex/codex"},
		{".nvm/versions/node/v24.0.0", "codex", "bin/codex"},
	} {
		t.Run(layout.prefix, func(t *testing.T) {
			root := fixtureRoot(t)
			home := filepath.Join(root, "home/u")
			scope := filepath.Join(home, layout.prefix, "lib/node_modules/@openai")
			bin := filepath.Join(scope, layout.vendor, "vendor", triple, layout.executable)
			linuxFixture(t, bin)
			if err := os.MkdirAll(filepath.Join(scope, "codex"), 0700); err != nil {
				t.Fatal(err)
			}
			manifest := filepath.Join(scope, "codex/package.json")
			if err := os.WriteFile(manifest, []byte(`{"name":"other"}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := findLinux(t.Context(), root, home); !errors.Is(err, ErrUnverified) {
				t.Fatalf("accepted unknown npm package: %v", err)
			}
			if err := os.WriteFile(manifest, []byte(`{"name":"@openai/codex"}`), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := findLinux(t.Context(), root, home); err != nil || got != bin {
				t.Fatal(got, err)
			}
		})
	}
}

func TestLinuxUnsafeInstallations(t *testing.T) {
	root := fixtureRoot(t)
	home := filepath.Join(root, "home/u")
	bin := filepath.Join(home, ".local/bin/codex")
	linuxFixture(t, bin)
	if got, err := findLinux(t.Context(), root, home); err != nil || got != bin {
		t.Fatal(got, err)
	}
	reject := func() {
		t.Helper()
		if got, err := findLinux(t.Context(), root, home); got != "" || !errors.Is(err, ErrUnverified) {
			t.Fatalf("accepted unsafe CLI %q, %v", got, err)
		}
	}
	for _, mode := range []os.FileMode{0777, 0600} {
		if err := os.Chmod(bin, mode); err != nil {
			t.Fatal(err)
		}
		reject()
	}
	if err := os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(bin, 64); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0"), 0700); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "random/codex")
	linuxFixture(t, other)
	if err := os.Symlink(other, bin); err != nil {
		t.Fatal(err)
	}
	reject()
}

func TestLinuxCommandIsolation(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "ignore")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid")
	t.Setenv("CODEX_HOME", "/tmp/other")
	t.Setenv("LD_PRELOAD", "/tmp/other.so")
	cmd := &exec.Cmd{}
	configureCommand(cmd, "/home/test user", "/tmp/isolated")
	if cmd.Dir != "/tmp/isolated" || !slices.Equal(cmd.Env, []string{"HOME=/home/test user", "TMPDIR=/tmp/isolated", "PATH=/usr/bin:/bin"}) {
		t.Fatal("wrong working directory or environment")
	}
}

func TestLinuxDesktopBundle(t *testing.T) {
	for _, location := range []string{"opt/ChatGPT/resources/codex-cli/bin/codex", "home/user/.local/share/Codex/resources/codex"} {
		root := fixtureRoot(t)
		src := filepath.Join(root, location)
		linuxFixture(t, src)
		home := filepath.Join(root, "home/user")
		if got, err := findLinux(t.Context(), root, home); err != nil || got != src {
			t.Fatal("missing host CLI", location, err)
		}
		if err := os.Chmod(filepath.Dir(src), 0777); err != nil {
			t.Fatal(err)
		}
		if _, err := findLinux(t.Context(), root, home); !errors.Is(err, ErrUnverified) {
			t.Fatal("untrusted bundle", err)
		}
	}
}
