package wsl

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

// Exercise the exact script sent through wsl.exe under an ordinary Linux
// account. All output goes into the disposable HOME. No package is executed.
func TestWSLBinaryTransfer(t *testing.T) {
	if runtime.GOARCH != "amd64" || os.Geteuid() == 0 {
		t.Skip("requires a non-root Linux x64 account")
	}
	parts, err := filepath.Glob("../../npm/assets/runtime/linux-x64/*.part")
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) == 0 {
		t.Skip("requires runtime assets")
	}
	var readers []io.Reader
	for _, part := range parts {
		f, err := os.Open(part)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		readers = append(readers, f)
	}

	home := t.TempDir()
	target := filepath.Join(home, ".local/share/cs-manager/bin/claude-science")
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	transfer := func(in io.Reader) error {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", installCLI)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		cmd.Stdin = in
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err := transfer(strings.NewReader("corrupt")); err == nil {
		t.Fatal("accepted corrupt upload")
	}
	if original, err := os.ReadFile(target); err != nil || string(original) != "old" {
		t.Fatal("replaced old version on failed upload", err)
	}
	if err := transfer(io.MultiReader(readers...)); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil || fmt.Sprintf("%x", h.Sum(nil)) != workspaceassets.LinuxCLIHash {
		t.Fatal("installed file mismatch", err)
	}
	if st, err := f.Stat(); err != nil || st.Mode().Perm() != 0700 {
		t.Fatal("incorrect permissions", err)
	}
}
