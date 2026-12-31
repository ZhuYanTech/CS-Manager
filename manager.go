package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

//go:embed VERSION
var buildVersion string

const npmPackage = "@zhuyan-tech/cs-manager"

func npmCommand(ctx context.Context, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		node, _ := exec.LookPath("node.exe")
		npm := filepath.Join(filepath.Dir(node), "node_modules", "npm", "bin", "npm-cli.js")
		return managerCommand(ctx, node, append([]string{npm}, args...)...)
	}
	if runtime.GOOS != "darwin" {
		return exec.CommandContext(ctx, "npm", args...)
	}
	path := os.Getenv("PATH") + ":/opt/homebrew/bin:/usr/local/bin"
	bin, err := exec.LookPath("npm")
	if err != nil {
		bin = "/opt/homebrew/bin/npm"
		if _, err := os.Stat(bin); err != nil {
			bin = "/usr/local/bin/npm"
		}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "PATH="+path)
	return cmd
}

const npmRegistryArg = "--registry=https://registry.npmjs.org"

var (
	errNPMUnpublished = errors.New("npm 尚未提供此包，当前版本可继续使用。")
	npmRelease        = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
)

// Different npm versions put JSON errors on stdout or diagnostics on stderr.
// Never show the raw output, which can contain local paths and registry data.
func npmFailure(ctx context.Context, out []byte, err error) error {
	if ctx.Err() != nil {
		return errors.New("npm 请求已取消或超时，请稍后再试。")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		for _, data := range [][]byte{out, exit.Stderr} {
			if strings.Contains(string(data), "E404") {
				return errNPMUnpublished
			}
		}
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return errors.New("未找到 npm，请安装 Node.js 20 或更高版本。")
	}
	return errors.New("无法读取 npm 版本，请检查网络和 npm 配置。")
}

func npmVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := npmCommand(ctx, "view", npmPackage+"@latest", "version", "--json", npmRegistryArg).Output()
	if err != nil {
		return "", npmFailure(ctx, b, err)
	}
	var v string
	if json.Unmarshal(b, &v) == nil {
		// npm reserves this placeholder until a new package's first release.
		if v == "0.0.0-stage" {
			return "", errNPMUnpublished
		}
		if npmRelease.MatchString(v) {
			return v, nil
		}
	}
	return "", errors.New("npm 返回了无法识别的版本。")
}

// A running app may be older than the global installation, particularly
// after a successful update or when launching a standalone copy.
func npmPackageDir(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	b, err := npmCommand(ctx, "root", "--global").Output()
	root := strings.TrimSpace(string(b))
	if err != nil || !filepath.IsAbs(root) {
		return "", errors.New("无法确认 npm 全局安装目录，请检查 npm 配置。")
	}
	return filepath.Join(root, npmPackage), nil
}

func npmInstalledVersion(ctx context.Context) (string, error) {
	dir, err := npmPackageDir(ctx)
	if err != nil {
		return "", err
	}
	return npmPackageVersion(dir)
}

func npmPackageVersion(dir string) (string, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil || !info.IsDir() {
		return "", errors.New("全局包目录不可用或为链接，请使用原安装方式更新。")
	}
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	var pkg struct{ Name, Version string }
	if err != nil || json.Unmarshal(data, &pkg) != nil || pkg.Name != npmPackage || !npmRelease.MatchString(pkg.Version) {
		return "", errors.New("无法确认已安装的 npm 包版本，请检查全局安装。")
	}
	return pkg.Version, nil
}

func upgradeManager(ctx context.Context, expected string) error {
	v, err := npmVersion(ctx)
	if err != nil {
		return err
	}
	cmp, err := compareVersions(v, strings.TrimSpace(buildVersion))
	if err != nil || v != expected || cmp <= 0 {
		return errors.New("没有匹配的新版本，请重新检查。")
	}
	installed, err := npmInstalledVersion(ctx)
	if err != nil {
		return err
	}
	if installed != "" {
		if cmp, _ := compareVersions(installed, v); cmp >= 0 {
			return errors.New("全局包已是此版本或更高版本。请退出管理器，再通过 cs-manager 启动新版。")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if out, err := npmCommand(ctx, "install", "--global", "--ignore-scripts", npmRegistryArg, npmPackage+"@"+v).Output(); err != nil {
		if failure := npmFailure(ctx, out, err); ctx.Err() != nil || errors.Is(failure, errNPMUnpublished) {
			return failure
		}
		return errors.New("npm 安装失败，请检查网络和全局安装目录的写入权限。")
	}
	if got, err := npmInstalledVersion(ctx); err != nil || got != v {
		return errors.New("无法核对更新后的全局包版本，请检查 npm 全局安装。")
	}
	return nil
}

func installLatestMac(ctx context.Context, app string) error {
	s, err := checkOfficial(ctx, app)
	if err != nil {
		return err
	}
	if !s.Available && s.scienceReady() {
		fmt.Println("已安装 Claude Science", s.Installed.Version)
		return nil
	}
	if !s.Available || !releaseNumber.MatchString(s.Latest) {
		return errors.New("没有可安装的官方版本，请先运行 cs-manager check-update。")
	}
	if !s.ChannelAvailable {
		fmt.Println("使用本机已验证的 Claude Science 归档", s.Latest)
	}
	if _, err := installOfficial(ctx, app, s.Latest); err != nil {
		return err
	}
	fmt.Println("已安装 Claude Science", s.Latest)
	return nil
}

func cli(args []string) error {
	ctx := context.Background()
	p := installedPath()
	if len(args) > 0 && (args[0] == "launch" || args[0] == "launch-local" || args[0] == "start") {
		if runtime.GOOS == "windows" && len(args) == 2 {
			p = args[1]
		}
		state, err := localInstallState(p)
		if err != nil {
			return err
		}
		if !state.scienceReady() || (runtime.GOOS == "windows" && p != "" && state.DetectedPath != p) {
			return errors.New("仅支持 Claude Science " + scienceVersion + "，请先打开 CS Manager 确认安装或更新。")
		}
		if runtime.GOOS == "windows" {
			p = state.DetectedPath
		}
	}
	switch {
	case len(args) == 1 && args[0] == "--version":
		fmt.Println(strings.TrimSpace(buildVersion))
		return nil
	case len(args) == 1 && args[0] == "check-update":
		s, err := checkOfficial(ctx, p)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(s)
	case len(args) == 1 && (args[0] == "launch-local" || (runtime.GOOS != "windows" && (args[0] == "start" || args[0] == "stop"))):
		return localInstanceAction(ctx, p, args[0])
	case runtime.GOOS == "darwin" && len(args) == 1 && args[0] == "install":
		return installLatestMac(ctx, p)
	case runtime.GOOS != "darwin" && len(args) == 1 && (args[0] == "install" || args[0] == "update"):
		msg, err := installOfficial(ctx, p, "")
		if runtime.GOOS == "windows" && msg != "" {
			fmt.Println(msg)
		}
		return err
	case len(args) == 2 && (args[0] == "install" || args[0] == "update"):
		_, err := installOfficial(ctx, p, args[1])
		return err
	case len(args) == 1 && args[0] == "restore":
		_, err := restoreOfficial(p)
		return err
	case runtime.GOOS == "windows" && len(args) == 2 && args[0] == "launch":
		return launchOriginal(args[1])
	case len(args) == 1 && args[0] == "launch":
		return launchOriginal(p)
	default:
		updateArg := "[版本]"
		if runtime.GOOS == "darwin" {
			updateArg = "<版本>"
		}
		return fmt.Errorf("用法：cs-manager [--version | check-update | install [版本] | update %s | restore | launch | launch-local | start | stop]。全局 npm 安装请用 self-update 更新 CS Manager", updateArg)
	}
}
