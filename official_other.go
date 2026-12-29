//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxcs"
	"github.com/ZhuYanTech/CS-Manager/internal/linuxrelease"
	"golang.org/x/sys/unix"
)

func managedCLI() (string, error) {
	d := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(d) {
		h, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		d = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(d, "cs-manager", "bin", "claude-science"), nil
}
func installedPath() string {
	p, e := managedCLI()
	if e == nil {
		if _, e = os.Lstat(p); e == nil {
			return p
		}
	}
	return linuxcs.Find()
}
func linuxInfo() linuxHost {
	b, _ := os.ReadFile("/etc/os-release")
	id, label := "", "Linux"
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, _ := strings.Cut(line, "=")
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			id = v
		case "PRETTY_NAME":
			label = v
		}
	}
	s := linuxHost{Distro: label, ID: id, Desktop: os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	v, _ := exec.CommandContext(ctx, "bwrap", "--version").Output()
	fields := strings.Fields(string(v))
	good := false
	if len(fields) == 2 {
		cmp, e := compareVersions(fields[1], "0.8")
		good = e == nil && cmp >= 0
	}
	if !good {
		s.Missing = append(s.Missing, "bubblewrap ≥ 0.8")
	} else if exec.CommandContext(ctx, "/usr/bin/bwrap", "--unshare-user", "--ro-bind", "/", "/", "--", "/bin/true").Run() != nil {
		s.SandboxIssue = "bubblewrap 无法创建用户命名空间。请管理员检查 AppArmor 或容器策略是否允许发行版的 bwrap 创建沙箱，再刷新。"
	}
	if _, e := exec.LookPath("socat"); e != nil {
		s.Missing = append(s.Missing, "socat")
	}
	return s
}
func linuxStatus(ctx context.Context, app, latest string) updateState {
	s := updateState{DetectedPath: app, ChannelAvailable: runtime.GOARCH == "amd64"}
	host := linuxInfo()
	s.Linux = &host
	if app != "" {
		v, active, e := linuxcs.Status(ctx, app)
		s.Installed.Version = v
		host.Active = active
		if active != nil {
			s.Running = *active
		}
		if e != nil {
			host.RuntimeError = e.Error()
		}
	}
	if latest != "" {
		s.setLinuxRelease(latest)
	}
	return s
}

func (s *updateState) setLinuxRelease(version string) {
	s.Latest = version
	if s.DetectedPath == "" {
		s.Available = true
	} else if s.Installed.Version != "" {
		cmp, e := compareVersions(version, s.Installed.Version)
		s.Available = e == nil && cmp > 0
	}
}

func checkOfficial(ctx context.Context, app string) (updateState, error) {
	s := linuxStatus(ctx, app, "")
	if !s.ChannelAvailable {
		return s, nil
	}
	r, err := linuxrelease.Latest(ctx)
	if err == nil {
		s.setLinuxRelease(r.Version)
	}
	return s, err
}
func ensureDeps(ctx context.Context) error {
	h := linuxInfo()
	if len(h.Missing) == 0 {
		return nil
	}
	if h.ID != "ubuntu" && h.ID != "debian" {
		return fmt.Errorf("请使用发行版包管理器安装 %s 后重试", strings.Join(h.Missing, "、"))
	}
	args := []string{"/usr/bin/apt-get", "install", "-y", "bubblewrap", "socat"}
	bin := "pkexec"
	if !h.Desktop {
		bin = "sudo"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return errors.New("依赖安装未完成。可在终端执行 sudo apt-get update && sudo apt-get install bubblewrap socat，然后重试")
	}
	if len(linuxInfo().Missing) > 0 {
		return errors.New("请检查发行版提供的 bubblewrap 是否至少为 0.8，并确认 socat 可用")
	}
	return nil
}
func localInstanceAction(_ context.Context, p, action string) error {
	if action == "launch-local" {
		action = "launch"
	}
	return linuxAction(action, p)
}

func launchOriginal(p string) error { return linuxAction("launch", p) }
func linuxAction(action, p string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if action == "deps" {
		return ensureDeps(ctx)
	}
	if p == "" {
		return errors.New("尚未找到 Claude Science")
	}
	switch action {
	case "stop":
		return linuxcs.Stop(ctx, p)
	case "start", "launch":
		if h := linuxInfo(); h.SandboxIssue != "" {
			return errors.New(h.SandboxIssue)
		}
		return linuxcs.Launch(ctx, p, action == "launch")
	}
	return errors.New("未知 Linux 操作")
}
func installOfficial(ctx context.Context, p, expected string) (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", errors.New("官方清单目前只提供 Linux x64")
	}
	if os.Geteuid() == 0 {
		return "", errors.New("请用自己的普通用户部署 CS，系统依赖会单独请求授权")
	}
	dest, e := managedCLI()
	if e != nil {
		return "", e
	}
	dir := filepath.Dir(dest)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	lock, e := os.Open(dir)
	if e != nil {
		return "", e
	}
	defer lock.Close()
	if unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return "", errors.New("另一项安装正在进行")
	}
	idle := func() error {
		if installedPath() != p {
			return errors.New("安装状态已变化，请刷新")
		}
		if p == "" {
			return nil
		}
		v, active, err := linuxcs.Status(ctx, p)
		if err != nil || active == nil || *active {
			return errors.New("后台正在运行或状态未知，请先确认已停止")
		}
		if expected != "" {
			cmp, e := compareVersions(v, expected)
			if e != nil || cmp >= 0 {
				return errors.New("当前版本已是目标版本或更高版本")
			}
		}
		return nil
	}
	r, e := linuxrelease.Latest(ctx)
	if e != nil {
		return "", e
	}
	if expected != "" && expected != r.Version {
		return "", errors.New("发布版本已经变化，请刷新")
	}
	expected = r.Version
	if e = idle(); e != nil {
		return "", e
	}
	if e = ensureDeps(ctx); e != nil {
		return "", e
	}
	f, e := os.CreateTemp(dir, ".install-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	e = linuxrelease.Fetch(ctx, r, f)
	ce := f.Close()
	if e != nil {
		return "", e
	}
	if ce != nil {
		return "", ce
	}
	if e = idle(); e != nil {
		return "", e
	}
	if e = os.Rename(f.Name(), dest); e != nil {
		return "", e
	}
	return dest, nil
}
func restoreOfficial(string) (string, error) {
	return "", errors.New("Linux 版暂不提供应用回滚")
}
