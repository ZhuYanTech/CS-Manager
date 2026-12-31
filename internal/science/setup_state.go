package science

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultDistro = "Ubuntu-24.04"

// Only a user-initiated setup creates this checkpoint. Discovery never creates one.
func setupMarker() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "CS Manager", "pending-wsl-distro"), nil
}

// Old releases saved just the distro. A restart hint applies only until this
// Windows boot ends, even if the installation still needs attention afterwards.
func pendingSetup(boot time.Time) (string, bool, error) {
	p, err := setupMarker()
	if err != nil {
		return "", false, err
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	s, restart := strings.CutPrefix(string(b), "restart\n")
	if restart {
		info, err := os.Stat(p)
		if err != nil {
			return "", false, err
		}
		restart = info.ModTime().After(boot)
	}
	if len(s) == 0 || len(s) > 256 || strings.ContainsAny(s, "\x00\r\n") {
		return "", false, errors.New("WSL 安装进度记录无效，请取消准备后重试")
	}
	return s, restart, nil
}
func SavePending(s string) error {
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
