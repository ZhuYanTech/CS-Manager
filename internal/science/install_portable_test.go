//go:build linux || windows

package science

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

// Both a Linux install and a Windows-to-WSL transfer use this exact staging
// path. Verify the bytes without running the downloaded program or using WSL.
func TestInstall160BundledOfflineLinux(t *testing.T) {
	assets, err := filepath.Abs("../../npm/assets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(assets, "runtime")); os.IsNotExist(err) {
		t.Skip("requires the bundled runtime parts")
	}
	t.Setenv("CS_MANAGER_ASSETS", assets)
	f, err := os.CreateTemp(t.TempDir(), "linux-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	last := 0
	err = stageLinux(t.Context(), f, func(p int, message string) {
		if p < last || message == "" {
			t.Fatalf("invalid progress %d after %d %q", p, last, message)
		}
		last = p
	})
	if err != nil || last != 80 {
		t.Fatal(last, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if n, err := io.Copy(h, f); err != nil || n != linuxArchiveSize || fmt.Sprintf("%x", h.Sum(nil)) != workspaceassets.LinuxCLIHash {
		t.Fatal("incorrect Linux payload", n, err)
	}
}
