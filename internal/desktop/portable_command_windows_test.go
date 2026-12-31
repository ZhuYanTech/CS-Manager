package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/hostcmd"
	"github.com/ZhuYanTech/CS-Manager/internal/selfupdate"
	"golang.org/x/sys/windows"
)

// Exercise the complete handoff with synthetic installation and upload
// callbacks. No WSL distro, host login, or real Science session is needed.
func TestWSLRelayHandoff(t *testing.T) {
	const system = `C:\Windows\System32`
	const distro = "My Ubuntu"
	for _, key := range []string{"OPENAI_API_KEY", "CODEX_HOME", "WSLENV", "ANTHROPIC_API_KEY", "PATH"} {
		t.Setenv(key, "never-forward")
	}
	list := func(_ context.Context, args ...string) ([]byte, error) {
		if len(args) == 6 && slices.Equal(args[:5], []string{"--distribution", distro, "--exec", "/bin/sh", "-c"}) {
			return []byte("ready"), nil
		}
		if !slices.Equal(args, []string{"--list", "--verbose"}) {
			t.Fatalf("unexpected list %v", args)
		}
		return []byte("* My Ubuntu   Running   2\r\n  Other   Stopped   1\r\n  docker-desktop   Running   2\r\n"), nil
	}
	payload := []byte("fixture payload\x00\xff\n")
	var upload *exec.Cmd
	send := func(c *exec.Cmd) error {
		upload = c
		b, err := io.ReadAll(c.Stdin)
		if err != nil || !bytes.Equal(b, payload) || c.Stdout != nil || c.Stderr != nil {
			t.Fatal("invalid payload or inherited pipes")
		}
		return nil
	}
	for _, name := range []string{"", "---", "Other", "docker-desktop", "My Ubuntu; exit 0"} {
		if c, err := prepareWSLRelay(t.Context(), system, name, payload, list, send); c != nil || err == nil || upload != nil {
			t.Fatalf("accepted unregistered WSL2 installation %s", name)
		}
	}
	c, err := prepareWSLRelay(t.Context(), system, distro, payload, list, send)
	if err != nil || upload == nil {
		t.Fatalf("handoff failed %v", err)
	}
	if c.Stdin != nil || c.Stdout != nil || c.Stderr != nil {
		t.Fatal("transport pipes already in use")
	}
	for cmd, script := range map[*exec.Cmd]string{upload: relayUpload, c: relayExec} {
		if len(cmd.Args) != 10 || cmd.Path != system+`\wsl.exe` || !slices.Equal(cmd.Args[1:8], []string{"--distribution", distro, "--exec", "/bin/sh", "-c", script, "cs-manager-relay"}) ||
			cmd.Args[8] == "" || cmd.Args[8] != upload.Args[8] || cmd.Args[9] != fmt.Sprintf("%x", sha256.Sum256(payload)) {
			t.Fatal("unbound or mismatched WSL arguments")
		}
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 || strings.Contains(strings.Join(cmd.Env, "\n"), "never-forward") {
			t.Fatal("unsafe process environment")
		}
	}
	c, err = prepareWSLRelay(t.Context(), system, distro, payload, list, func(*exec.Cmd) error { return errors.New("private details") })
	if err == nil || c != nil || strings.Contains(err.Error(), "private details") {
		t.Fatal("unsanitized deployment failure")
	}
}

func TestBackgroundCommandsAvoidConsole(t *testing.T) {
	for _, cmd := range []*exec.Cmd{
		selfupdate.NPMCommand(t.Context(), "root", "--global"),
		hostcmd.Command(t.Context(), "wsl.exe", "--status"),
		hostcmd.Command(t.Context(), "powershell.exe", "-NoProfile"),
	} {
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
			t.Fatalf("%q could allocate a console", cmd.Path)
		}
	}
}

func TestWSLRelayUsesExplicitManagedAccount(t *testing.T) {
	const name = "Ubuntu-24.04"
	probe := func(_ context.Context, args ...string) ([]byte, error) {
		switch {
		case slices.Equal(args, []string{"--list", "--verbose"}):
			return []byte("* " + name + "    Running    2"), nil
		case len(args) == 6 && slices.Equal(args[:3], []string{"--distribution", name, "--exec"}):
			return []byte("user"), nil
		case len(args) == 8 && slices.Equal(args[:5], []string{"--distribution", name, "--user", "csmanager", "--exec"}):
			return []byte("ready"), nil
		}
		t.Fatal("unexpected call during relay startup", args)
		return nil, nil
	}
	var upload *exec.Cmd
	cmd, err := prepareWSLRelay(t.Context(), `C:\Windows\System32`, name, []byte("fixture"), probe, func(c *exec.Cmd) error { upload = c; return nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []*exec.Cmd{upload, cmd} {
		if c == nil || len(c.Args) != 12 || !slices.Equal(c.Args[1:6], []string{"--distribution", name, "--user", "csmanager", "--exec"}) {
			t.Fatal("account mismatch", c)
		}
	}
}
