package science

import (
	"context"
	"slices"

	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
)

// Run the same read-only checks on first open, manual rescan and after install.
// A pending target does not imply a reboot or a registered distribution.
func ScanWindows(ctx context.Context, selected, pending string, restart bool, host func(context.Context) (bool, error), run wsl.Run, report InstallReport) (State, error) {
	s := State{Latest: Version, WSLPending: pending, WSLStage: "checking"}
	if restart {
		s.WSLStage = "restart"
		return s, nil
	}
	report.send(checkWSL, "正在检查 WSL2 和虚拟机平台")
	ready, err := host(ctx)
	if err != nil {
		return s, err
	}
	if !ready {
		s.WSLStage = "enable"
		return s, nil
	}
	s.WSLStage = "distro"
	report.send(CheckUbuntu, "正在检查已注册的发行版、普通用户和依赖")
	names, err := wsl.List(ctx, run)
	if err != nil || len(names) == 0 {
		return s, err
	}
	s.WSLStage, s.WSLLinux = "available", names
	s.WSLEnv = make(map[string]string)
	accounts := make(map[string]wsl.Account)
	for _, name := range names {
		if selected != "" && name != selected {
			continue
		}
		state, account := wsl.Resolve(ctx, run, name)
		accounts[name] = account
		s.WSLEnv[name] = state
		if state == "ready" || state == "missing" {
			if s.DetectedPath == "" || name == DefaultDistro {
				s.DetectedPath = name
			}
		}
	}
	if s.DetectedPath == "" {
		if slices.Contains(names, DefaultDistro) {
			s.DetectedPath = DefaultDistro
		} else {
			for _, name := range names {
				if wsl.CanInitialize(name) && (s.WSLEnv[name] == "user" || s.WSLEnv[name] == "unavailable") {
					s.DetectedPath = name
					break
				}
			}
			if s.DetectedPath == "" {
				s.WSLStage = "distro"
			}
		}
	}
	// Prefer an existing, usable installation, then one needing repair.
	if s.WSLEnv[s.DetectedPath] == "ready" {
		report.send(CheckScience, "正在检查 Claude Science 版本")
	}
	for _, name := range names {
		if env := s.WSLEnv[name]; env != "ready" && env != "missing" {
			continue
		}
		session := accounts[name].Bind(run)
		v := wsl.InstalledVersion(ctx, session, name)
		if v == "" {
			continue
		}
		active, _ := wsl.Running(ctx, session, name)
		s.WSL = append(s.WSL, RuntimeInstall{name, v, active})
		if s.Installed.Version == "" || v == Version && !s.WindowsReady() {
			s.WSLStage, s.DetectedPath = "available", name
			s.Installed.Version = v
			s.Running = active != nil && *active
		}
	}
	return s, ctx.Err()
}

func (s State) WindowsReady() bool {
	return s.WSLStage == "available" && s.WSLPending == "" && s.Installed.Version == Version && s.WSLEnv[s.DetectedPath] == "ready"
}

func ShouldResume(s State) bool {
	return s.WSLPending != "" && (s.WSLStage == "available" || s.WSLStage == "distro")
}
