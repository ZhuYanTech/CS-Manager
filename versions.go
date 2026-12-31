package main

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var releaseNumber = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){1,2}$`)

type runtimeInstall struct {
	Distro, Version string
	Running         *bool `json:"running"`
}

type appIdentity struct {
	Version  string
	CDHash   string
	Official bool
}
type linuxHost struct {
	Distro, ID, RuntimeError, SandboxIssue string
	Desktop                                bool
	Active                                 *bool
	Missing                                []string
}
type updateState struct {
	backupVersion    string
	Linux            *linuxHost        `json:"linux,omitempty"`
	WSLStage         string            `json:"wslStage,omitempty"`
	WSLEnv           map[string]string `json:"wslEnvironment,omitempty"`
	WSLLinux         []string          `json:"wslDistros,omitempty"`
	WSLPending       string            `json:"wslPending,omitempty"`
	WSL              []runtimeInstall  `json:"wsl,omitempty"`
	DetectedPath     string            `json:"detectedPath,omitempty"`
	ChannelAvailable bool              `json:"officialChannelAvailable"`
	Installed        appIdentity
	Latest           string
	Available        bool
	Running          bool
	DesktopRunning   bool  `json:"desktopRunning,omitempty"`
	LocalRunning     *bool `json:"localRunning,omitempty"`
}

func versionParts(v string) ([3]int, error) {
	var n [3]int
	if !releaseNumber.MatchString(v) {
		return n, errors.New("版本号格式无法识别")
	}
	for i, s := range strings.Split(v, ".") {
		n[i], _ = strconv.Atoi(s)
	}
	return n, nil
}
func compareVersions(a, b string) (int, error) {
	left, err := versionParts(a)
	if err != nil {
		return 0, err
	}
	right, err := versionParts(b)
	if err != nil {
		return 0, err
	}
	return slices.Compare(left[:], right[:]), nil
}
