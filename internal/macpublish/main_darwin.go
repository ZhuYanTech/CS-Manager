// Command macpublish commits a staged Manager bundle on the same volume.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: macpublish staged.app destination.app")
		os.Exit(2)
	}
	if err := publish(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func publish(stage, dest string) error {
	if filepath.Ext(dest) != ".app" {
		return errors.New("expected .app output path")
	}
	if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
		return unix.RenamexNp(stage, dest, unix.RENAME_EXCL)
	} else if err != nil {
		return err
	}
	// After a swap the staging directory owns the old app. Never discard an
	// unrelated app, symlinks or additional files someone put in the bundle.
	err := filepath.WalkDir(dest, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dest, path)
		if err != nil {
			return err
		}
		next, err := os.Lstat(filepath.Join(stage, rel))
		if err != nil || next.Mode().Type() != entry.Type() || entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("unexpected entry %q, leaving the previous app intact", path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	plist := filepath.Join(dest, "Contents/Info.plist")
	id, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", plist).Output()
	if err != nil || strings.TrimSpace(string(id)) != "local.csescape.official-manager" {
		return errors.New("output does not belong to CS Manager")
	}
	return unix.RenamexNp(stage, dest, unix.RENAME_SWAP)
}
