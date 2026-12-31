package science

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInstall160MeasuredProgressAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out bytes.Buffer
	var marks []int
	w := &installWriter{ctx: ctx, dest: &out, total: 10, report: func(p int, _ string) { marks = append(marks, p) }}
	for _, text := range []string{"123", "456789", "0"} {
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(marks, []int{38, 74, 80}) {
		t.Fatal(marks)
	}
	cancel()
	if _, err := w.Write([]byte("extra")); !errors.Is(err, context.Canceled) || out.String() != "1234567890" {
		t.Fatal(err, out.String())
	}
}

func TestInstall160ArchivePrecedence(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CS_MANAGER_ASSETS", root)
	fallback := filepath.Join(root, "cached")
	asset := filepath.Join(root, "asset")
	write := func(file, text string) {
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(fallback, "data")
	if file, err := archiveCandidate("asset", fallback, 4); file != fallback || err != nil {
		t.Fatal(file, err)
	}
	write(asset, "data")
	if file, err := archiveCandidate("asset", fallback, 4); file != asset || err != nil {
		t.Fatal(file, err)
	}
	write(asset, "bad")
	if _, err := archiveCandidate("asset", fallback, 4); err == nil {
		t.Fatal("accepted a truncated bundled archive")
	}
}

func TestIncompletePartsStopInstallation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CS_MANAGER_ASSETS", root)
	dir := filepath.Join(root, "runtime", "linux-x64")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "00.part"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	path, cleanup, err := bundledArchive(t.Context(), "operon-linux-x64", nil)
	defer cleanup()
	if path != "" || err == nil {
		t.Fatal("partial bundle must not bypass verification")
	}
}
