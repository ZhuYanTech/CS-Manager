package chatgpt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWindowsInstallationLocations(t *testing.T) {
	paths := windowsCandidates(`C:\Users\测试`, `C:\Users\测试\AppData\Local`, `C:\Users\测试\AppData\Roaming`, `C:\Program Files`)
	for _, want := range []string{
		`C:\Users\测试\AppData\Local\Programs\OpenAI\Codex\bin\codex.exe`,
		`C:\Users\测试\.codex\packages\standalone\current\bin\codex.exe`,
		`C:\Users\测试\AppData\Roaming\npm\node_modules\@openai\codex\node_modules\@openai\codex-win32-x64\vendor\x86_64-pc-windows-msvc\bin\codex.exe`,
		`C:\Program Files\nodejs\node_modules\@openai\codex\vendor\x86_64-pc-windows-msvc\codex\codex.exe`,
	} {
		if !slices.Contains(paths, want) {
			t.Errorf("missing %q", want)
		}
	}
	if paths := windowsCandidates("", `\\server\share`, `C:relative`, `..\untrusted`); len(paths) != 0 {
		t.Fatalf("unsafe paths: %v", paths)
	}
}

func TestWindowsVerifierAndStoreFallback(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "codex.exe")
	store := filepath.Join(dir, "app", "resources", "codex.exe")
	if err := os.MkdirAll(filepath.Dir(store), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{exe, store, filepath.Join(dir, "codex.cmd"), filepath.Join(dir, "codex.ps1")} {
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var checked []string
	verify := func(_ context.Context, p string) bool {
		checked = append(checked, p)
		return strings.EqualFold(p, store)
	}
	apps := func() []string { return []string{`\\server\share`, dir} }
	noStore := func() []string { return nil }
	unsafe := []string{filepath.Join(dir, "codex.cmd"), filepath.Join(dir, "codex.ps1"), `codex.exe`, `\\server\share\codex.exe`}
	if _, err := findWindows(t.Context(), unsafe, noStore, verify); !errors.Is(err, ErrNotInstalled) || len(checked) != 0 {
		t.Fatal("unsafe shim or remote path reached signature check", err)
	}
	got, err := findWindows(t.Context(), []string{exe, exe}, apps, verify)
	if err != nil || !strings.EqualFold(got, store) || len(checked) != 2 || !strings.EqualFold(checked[0], exe) {
		t.Fatalf("got %q, %v, checked %v", got, err, checked)
	}
	if got, err := findWindows(t.Context(), []string{exe}, noStore, openAISignature); got != "" || !errors.Is(err, ErrUnverified) {
		t.Fatal("accepted unsigned executable", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := findWindows(ctx, nil, apps, verify); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation", err)
	}
}

func TestWindowsHostEnvironment(t *testing.T) {
	for _, key := range []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "CODEX_HOME", "WSLENV", "ANTHROPIC_API_KEY", "PATH"} {
		t.Setenv(key, "never-forward")
	}
	cmd := &exec.Cmd{}
	configureCommand(cmd, `C:\Users\测试`, `C:\Temp\isolated`)
	env := strings.Join(cmd.Env, "\n")
	if strings.Contains(env, "never-forward") || cmd.Dir != `C:\Temp\isolated` || cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
		t.Fatal("environment must be isolated and console hidden")
	}
	for _, v := range []string{`USERPROFILE=C:\Users\测试`, `HOME=C:\Users\测试`, `TMP=C:\Temp\isolated`, `TEMP=C:\Temp\isolated`} {
		if !slices.Contains(cmd.Env, v) {
			t.Errorf("missing %q", v)
		}
	}
}
