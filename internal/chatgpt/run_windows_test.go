package chatgpt

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const fakeCodex = "模拟 Codex.exe"

var blockedHostVars = []string{"CODEX_HOME", "OPENAI_API_KEY", "OPENAI_BASE_URL", "ANTHROPIC_API_KEY", "WSLENV", "WSL_DISTRO_NAME"}

// serve supplies the real app-server argv and a restricted environment, so
// identify the helper by the name of our private copy of the test executable.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == fakeCodex {
		base := filepath.Dir(os.Args[0])
		if err := runFakeCodex(base); err != nil {
			_ = os.WriteFile(filepath.Join(base, "failure"), []byte(err.Error()), 0600)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakeCodex(base string) error {
	profile := filepath.Join(base, "主机用户 Alice")
	if os.Getenv("USERPROFILE") != profile || os.Getenv("HOME") != profile {
		return fmt.Errorf("expected the Windows host profile")
	}
	for _, key := range blockedHostVars {
		if _, ok := os.LookupEnv(key); ok {
			return fmt.Errorf("unexpected environment variable %s", key)
		}
	}
	dir := os.Getenv("TMP")
	wd, err := os.Getwd()
	if err != nil || !strings.EqualFold(wd, dir) || os.Getenv("TEMP") != dir {
		return fmt.Errorf("working directory and temporary directory differ")
	}
	if !slices.Equal(os.Args[1:], []string{"app-server", "--stdio", "--forced-login-method", "chatgpt", "--log-dir", dir, "-c", `model_provider="openai"`}) {
		return fmt.Errorf("unexpected app-server arguments")
	}
	if err := os.WriteFile(filepath.Join(base, "workdir"), []byte(dir), 0600); err != nil {
		return err
	}

	// Only the artificial profile can supply a login. Never open Codex state.
	replies := []string{hello, "", `{"id":2,"result":{"account":null}}`}
	if _, err := os.Stat(filepath.Join(profile, "fixture-login")); err == nil {
		replies[2] = login
		replies = append(replies,
			`{"id":3,"result":{"data":[{"id":"test-a"}],"nextCursor":"p2"}}`,
			`{"id":4,"result":{"data":[{"id":"test-b"}]}}`,
			`{"id":5,"result":{"rateLimits":null}}`)
	}
	var wire bytes.Buffer
	scan := bufio.NewScanner(os.Stdin)
	for i := 0; scan.Scan(); i++ {
		if i >= len(replies) {
			return fmt.Errorf("unexpected extra RPC")
		}
		fmt.Fprintln(&wire, scan.Text())
		if replies[i] != "" { // initialized is a notification
			if _, err := fmt.Fprintln(os.Stdout, replies[i]); err != nil {
				return err
			}
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(base, "wire"), wire.Bytes(), 0600)
}

func TestWindowsServeUsesHostLoginAndReadsOnlyCatalog(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", "/home/wsl-user")
	for _, key := range blockedHostVars {
		t.Setenv(key, "do-not-forward")
	}
	for _, name := range []string{"signed-out", "signed-in"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			exe := filepath.Join(base, fakeCodex)
			if err := os.WriteFile(exe, data, 0700); err != nil {
				t.Fatal(err)
			}
			profile := filepath.Join(base, "主机用户 Alice")
			if err := os.Mkdir(profile, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("USERPROFILE", profile)
			t.Setenv("TMP", profile)
			t.Setenv("TEMP", profile)
			signedIn := name == "signed-in"
			if signedIn {
				if err := os.WriteFile(filepath.Join(profile, "fixture-login"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			catalog, err := serve(ctx, exe)
			if reason, e := os.ReadFile(filepath.Join(base, "failure")); e == nil {
				t.Fatal(string(reason))
			}
			methods := []string{"initialize", "initialized", "account/read"}
			if signedIn {
				if err != nil || catalog.Plan != "pro" || len(catalog.Models) != 2 || catalog.Models[0].ID != "test-a" || catalog.Models[1].ID != "test-b" {
					t.Fatalf("unexpected catalog %+v, error %v", catalog, err)
				}
				methods = append(methods, "model/list", "model/list", "account/rateLimits/read")
			} else if err == nil || !strings.Contains(err.Error(), "登录") || len(catalog.Models) != 0 {
				t.Fatalf("expected login required, got %+v, %v", catalog, err)
			}
			wire, err := os.ReadFile(filepath.Join(base, "wire"))
			if err != nil {
				t.Fatal(err)
			}
			params := requests(t, bytes.NewBuffer(wire), methods...)
			if params[2]["refreshToken"] != false || (signedIn && (params[3]["modelProvider"] != "openai" || params[4]["cursor"] != "p2")) {
				t.Fatal("unexpected discovery parameters")
			}
			dir, err := os.ReadFile(filepath.Join(base, "workdir"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(string(dir)); !os.IsNotExist(err) {
				t.Fatal("app-server temporary directory not cleaned up")
			}
		})
	}
}
