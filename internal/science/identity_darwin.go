package science

import (
	"errors"
	"os"
	"path/filepath"
)

const pinnedCDHash = "14bcf43a0bcd02409837a8b84cf6bd74b3e48b21"

func PinnedSource() Identity {
	return Identity{Version: Version, CDHash: pinnedCDHash, Official: true}
}

var SupportDir = defaultSupportDir

func defaultSupportDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("无法定位 macOS 用户目录")
	}
	return filepath.Join(home, "Library", "Application Support", "CS Manager"), nil
}

func (s *State) Ready() bool {
	return s.DetectedPath != "" && s.Installed == PinnedSource()
}
