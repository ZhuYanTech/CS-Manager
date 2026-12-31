// Package selfupdate manages global npm upgrades and verifies the new CS Manager launcher.
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostcmd"
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
)

const PackageName = "@zhuyan-tech/cs-manager"

func NPMCommand(ctx context.Context, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		node, _ := exec.LookPath("node.exe")
		npm := filepath.Join(filepath.Dir(node), "node_modules", "npm", "bin", "npm-cli.js")
		return hostcmd.Command(ctx, node, append([]string{npm}, args...)...)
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
	ErrUnpublished = errors.New("npm 尚未提供此包，当前版本可继续使用。")
	npmRelease     = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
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
				return ErrUnpublished
			}
		}
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return errors.New("未找到 npm，请安装 Node.js 20 或更高版本。")
	}
	return errors.New("无法读取 npm 版本，请检查网络和 npm 配置。")
}

func LatestVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := NPMCommand(ctx, "view", PackageName+"@latest", "version", "--json", npmRegistryArg).Output()
	if err != nil {
		return "", npmFailure(ctx, b, err)
	}
	var v string
	if json.Unmarshal(b, &v) == nil {
		// npm reserves this placeholder until a new package's first release.
		if v == "0.0.0-stage" {
			return "", ErrUnpublished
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
	b, err := NPMCommand(ctx, "root", "--global").Output()
	root := strings.TrimSpace(string(b))
	if err != nil || !filepath.IsAbs(root) {
		return "", errors.New("无法确认 npm 全局安装目录，请检查 npm 配置。")
	}
	return filepath.Join(root, PackageName), nil
}

func InstalledVersion(ctx context.Context) (string, error) {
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
	if err != nil || json.Unmarshal(data, &pkg) != nil || pkg.Name != PackageName || !npmRelease.MatchString(pkg.Version) {
		return "", errors.New("无法确认已安装的 npm 包版本，请检查全局安装。")
	}
	return pkg.Version, nil
}

func Upgrade(ctx context.Context, expected, buildVersion string) error {
	v, err := LatestVersion(ctx)
	if err != nil {
		return err
	}
	cmp, err := versions.Compare(v, strings.TrimSpace(buildVersion))
	if err != nil || v != expected || cmp <= 0 {
		return errors.New("没有匹配的新版本，请重新检查。")
	}
	installed, err := InstalledVersion(ctx)
	if err != nil {
		return err
	}
	if installed != "" {
		if cmp, _ := versions.Compare(installed, v); cmp >= 0 {
			return errors.New("全局包已是此版本或更高版本。请退出管理器，再通过 cs-manager 启动新版。")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if out, err := NPMCommand(ctx, "install", "--global", "--ignore-scripts", npmRegistryArg, PackageName+"@"+v).Output(); err != nil {
		if failure := npmFailure(ctx, out, err); ctx.Err() != nil || errors.Is(failure, ErrUnpublished) {
			return failure
		}
		return errors.New("npm 安装失败，请检查网络和全局安装目录的写入权限。")
	}
	if got, err := InstalledVersion(ctx); err != nil || got != v {
		return errors.New("无法核对更新后的全局包版本，请检查 npm 全局安装。")
	}
	return nil
}
