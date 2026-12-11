package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const defaultDistro = "Ubuntu-24.04"

// Only a user-initiated setup creates this checkpoint. Discovery never creates one.
func setupMarker() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "CS Manager", "pending-wsl-distro"), nil
}
func pendingDistro() (string, error) {
	p, err := setupMarker()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	s := string(b)
	if len(s) == 0 || len(s) > 256 || strings.ContainsAny(s, "\x00\r\n") {
		return "", errors.New("WSL 安装进度记录无效，请取消后重试")
	}
	return s, nil
}
func savePending(s string) error {
	p, err := setupMarker()
	if err != nil {
		return err
	}
	if s == "" {
		err = os.Remove(p)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".wsl-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(s)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), p)
}
