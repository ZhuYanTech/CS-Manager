//go:build linux

package science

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
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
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
func InstalledPath() string {
	p, e := managedCLI()
	if e == nil {
		if _, e = os.Lstat(p); e == nil {
			return p
		}
	}
	return linuxcs.Find()
}
func linuxInfo() LinuxHost {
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
	s := LinuxHost{Distro: label, ID: id, Desktop: os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	v, _ := exec.CommandContext(ctx, "bwrap", "--version").Output()
	fields := strings.Fields(string(v))
	good := false
	if len(fields) == 2 {
		cmp, e := versions.Compare(fields[1], "0.8")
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
func LinuxStatus(ctx context.Context, app, latest string) State {
	s := State{DetectedPath: app, ChannelAvailable: runtime.GOARCH == "amd64"}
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

func (s *State) setLinuxRelease(version string) {
	s.Latest = version
	if s.DetectedPath == "" {
		s.Available = true
	} else if s.Installed.Version != "" {
		cmp, e := versions.Compare(version, s.Installed.Version)
		s.Available = e == nil && cmp > 0
	}
}

func LocalInstallState(app string) (State, error) {
	return CheckOfficial(context.Background(), app)
}

func CheckOfficial(ctx context.Context, app string) (State, error) {
	return LinuxStatus(ctx, app, Version), ctx.Err()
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
	return LinuxAction(action, p)
}

func LaunchOriginal(p string) error { return LinuxAction("launch", p) }
func LinuxAction(action, p string) error {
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
		if v, _, _ := linuxcs.Status(ctx, p); v != Version {
			return errors.New("请先安装官方 Claude Science " + Version)
		}
		if h := linuxInfo(); h.SandboxIssue != "" {
			return errors.New(h.SandboxIssue)
		}
		return linuxcs.Launch(ctx, p, action == "launch")
	}
	return errors.New("未知 Linux 操作")
}
func InstallOfficial(ctx context.Context, p, expected string) (string, error) {
	if expected != "" && expected != Version {
		return "", errors.New("仅支持官方 Claude Science " + Version)
	}
	return installLinux(ctx, p, nil, nil)
}

func InstallPinned(ctx context.Context, p string, before State, progress func(int, string)) (string, error) {
	report := InstallReport(progress)
	dest, err := installLinux(ctx, p, &before, report)
	if err != nil {
		return "", err
	}
	v, _, _ := linuxcs.Status(ctx, dest)
	if v != Version {
		return "", errors.New("无法确认已安装的 Claude Science 版本")
	}
	report.send(100, installSucceeded)
	return "", nil
}

func installLinux(ctx context.Context, p string, before *State, report InstallReport) (string, error) {
	report.send(2, "正在检查本机安装")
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
		if InstalledPath() != p {
			return errors.New("安装状态已变化，请刷新")
		}
		if p == "" {
			return nil
		}
		if p == dest {
			info, err := os.Lstat(p)
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("安装位置不是普通文件，请检查目录")
			}
		}
		v, active, err := linuxcs.Status(ctx, p)
		if err != nil || active == nil || *active {
			return errors.New("后台正在运行或状态未知，请先确认已停止")
		}
		if before != nil && before.Installed.Version != v {
			return errors.New("安装状态已变化，请刷新")
		}
		if cmp, e := versions.Compare(v, Version); e != nil || cmp >= 0 {
			return errors.New("当前版本无法识别，或已为目标版本及更高版本")
		}
		return nil
	}
	if e = idle(); e != nil {
		return "", e
	}
	report.send(10, "正在检查系统依赖")
	if e = ensureDeps(ctx); e != nil {
		return "", e
	}
	f, e := os.CreateTemp(dir, ".install-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	e = stageLinux(ctx, f, report)
	if e == nil {
		e = f.Chmod(0700)
	}
	ce := f.Close()
	if e != nil {
		return "", e
	}
	if ce != nil {
		return "", ce
	}
	report.send(90, "正在安装 Claude Science")
	if e = idle(); e != nil {
		return "", e
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p == dest {
		e = os.Rename(f.Name(), dest)
	} else {
		// Never replace a file that appeared after confirmation.
		e = os.Link(f.Name(), dest)
	}
	if e != nil {
		return "", e
	}
	return dest, nil
}
func RestoreOfficial(string) (string, error) {
	return "", errors.New("Linux 版暂不提供应用回滚")
}

func OpenBrowser(target string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xdg-open", target)
	cmd.WaitDelay = time.Second
	return cmd.Run()
}
