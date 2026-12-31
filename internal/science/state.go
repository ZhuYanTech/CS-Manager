// Package science checks, installs and launches the supported Claude Science release.
package science

type RuntimeInstall struct {
	Distro, Version string
	Running         *bool `json:"running"`
}

type Identity struct {
	Version  string
	CDHash   string
	Official bool
}
type LinuxHost struct {
	Distro, ID, RuntimeError, SandboxIssue string
	Desktop                                bool
	Active                                 *bool
	Missing                                []string
}
type State struct {
	backupVersion    string
	Linux            *LinuxHost        `json:"linux,omitempty"`
	WSLStage         string            `json:"wslStage,omitempty"`
	WSLEnv           map[string]string `json:"wslEnvironment,omitempty"`
	WSLLinux         []string          `json:"wslDistros,omitempty"`
	WSLPending       string            `json:"wslPending,omitempty"`
	WSL              []RuntimeInstall  `json:"wsl,omitempty"`
	DetectedPath     string            `json:"detectedPath,omitempty"`
	ChannelAvailable bool              `json:"officialChannelAvailable"`
	Installed        Identity
	Latest           string
	Available        bool
	Running          bool
	DesktopRunning   bool  `json:"desktopRunning,omitempty"`
	LocalRunning     *bool `json:"localRunning,omitempty"`
}
