package wsl

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

func execute(ctx context.Context, run Run, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := run(ctx, args...)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

// List returns eligible registered WSL2 distributions in default-first order.
func List(ctx context.Context, run Run) ([]string, error) {
	out, err := execute(ctx, run, "--list", "--verbose")
	if err == nil {
		return distros(out), nil
	}
	// --verbose fails when no distro is registered. --quiet succeeds with
	// empty output on modern WSL. Never treat a failed enumeration as empty.
	quiet, quietErr := execute(ctx, run, "--list", "--quiet")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if quietErr == nil && strings.TrimSpace(decode(quiet)) == "" {
		return nil, nil
	}
	// Some inbox releases fail both commands and print localized help.
	// The two example commands are invariant across display languages.
	if quietErr != nil && noDistributions(out, err) && noDistributions(quiet, quietErr) {
		return nil, nil
	}
	return nil, fmt.Errorf("无法读取 WSL2 发行版列表，请重新检测：%w", err)
}

func noDistributions(out []byte, err error) bool {
	text := decode(out)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		text += decode(exit.Stderr)
	}
	return strings.Contains(text, "--list --online") && strings.Contains(text, "--install")
}

// The regular picker excludes WSL1 and in-progress registrations. Never
// attempt a second installation or a conversion over a name they already own.
func CheckNewName(ctx context.Context, run Run, name string) error {
	out, err := execute(ctx, run, "--list", "--all", "--quiet")
	if err != nil {
		if noDistributions(out, err) {
			return nil
		}
		return fmt.Errorf("无法确认发行版名称，请重新检测：%w", err)
	}
	for _, line := range strings.Split(decode(out), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), name) {
			return fmt.Errorf("%s 已存在，请等待注册完成，或确认该发行版使用 WSL2 后重新检测", name)
		}
	}
	return nil
}

func requireRegistered(ctx context.Context, run Run, name string) error {
	if safeName(name) {
		names, err := List(ctx, run)
		if err != nil {
			return err
		}
		if slices.Contains(names, name) {
			return nil
		}
	}
	return errors.New("请选择已注册的 WSL2 发行版")
}

const ordinaryUser = `test "$(id -u)" -gt 0`
const aptDistro = `. /etc/os-release && { test "$ID" = debian || test "$ID" = ubuntu; } && command -v apt-get >/dev/null && command -v dpkg >/dev/null`
const dependencies = `if command -v socat >/dev/null &&
    test -s /etc/ssl/certs/ca-certificates.crt &&
    test "$(dpkg-query -W -f='${db:Status-Status}' ca-certificates 2>/dev/null)" = installed &&
    bwrap_version=$(bwrap --version) && dpkg --compare-versions "${bwrap_version#bubblewrap }" ge 0.8; then
    echo ready
else
    echo missing
fi`
const installPackages = `export DEBIAN_FRONTEND=noninteractive
apt-get update && exec apt-get install -y --no-install-recommends ca-certificates bubblewrap socat`
const supportedVersion = "0.1.76"
const noManagedCLI = `test ! -e "$HOME/.local/share/cs-manager/bin/claude-science" && test ! -L "$HOME/.local/share/cs-manager/bin/claude-science"`

// Receive only bytes already verified on the host. Keep user-managed installs
// and project data intact and re-check the digest before publishing in WSL.
const installCLI = ordinaryUser + ` || exit 1
set -eu
export PATH=/usr/bin:/bin
test "$(uname -m)" = x86_64
umask 077
dir="$HOME/.local/share/cs-manager/bin"
mkdir -p -- "$dir"
test ! -L "$dir"
dest="$dir/claude-science"
previous=''
test ! -L "$dest"
if test -e "$dest"; then
  test -f "$dest" && test -x "$dest" || exit 1
  previous=$(sha256sum < "$dest")
fi
file=$(mktemp "$dir/.install-XXXXXXXX")
trap 'rm -f -- "$file"' EXIT
cat > "$file"
sum=$(sha256sum < "$file")
test "${sum%% *}" = "` + workspaceassets.LinuxCLIHash + `"
chmod 700 "$file"
if test -n "${previous:-}"; then
  test ! -L "$dest"
  test "$(sha256sum < "$dest")" = "$previous"
  mv -T -- "$file" "$dest"
else
  ln -T -- "$file" "$dest"
fi`

func canUpgrade(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 || parts[0] != "0" || (parts[1] != "0" && parts[1] != "1") {
		return false
	}
	patch, err := strconv.ParseUint(parts[2], 10, 32)
	return err == nil && (parts[1] == "0" || patch < 76)
}

func prerequisites(ctx context.Context, run Run, name string) (bool, error) {
	out, err := inDistro(ctx, run, name, dependencies)
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(string(out)) {
	case "ready":
		return true, nil
	case "missing":
		return false, nil
	default:
		return false, errors.New("无法确认 Linux 依赖，请重新检测")
	}
}

// Deploy installs prerequisites and the official CLI for the selected ordinary account.
func Deploy(ctx context.Context, run Run, name string, upload Run) error {
	if err := requireRegistered(ctx, run, name); err != nil {
		return err
	}
	if _, err := inDistro(ctx, run, name, ordinaryUser); err != nil {
		return fmt.Errorf("Linux 普通用户验证失败，请重试环境准备：%w", err)
	}
	if _, err := inDistro(ctx, run, name, aptDistro); err != nil {
		return fmt.Errorf("请选择支持 apt 的 Debian 或 Ubuntu：%w", err)
	}
	ready, err := prerequisites(ctx, run, name)
	if err != nil {
		return err
	}
	if !ready {
		if _, err := execute(ctx, run, "--distribution", name, "--user", "root", "--exec", "/bin/sh", "-c", installPackages); err != nil {
			return fmt.Errorf("安装 Linux 依赖失败，请检查网络和 apt 软件源后重试：%w", err)
		}
		ready, err = prerequisites(ctx, run, name)
		if err != nil {
			return err
		}
		if !ready {
			return errors.New("请检查软件源是否提供 ca-certificates、bubblewrap >= 0.8 和 socat")
		}
	}
	out, err := inDistro(ctx, run, name, probe)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		match := version.FindStringSubmatch(strings.TrimSpace(string(out)))
		if match == nil {
			return errors.New("无法识别现有 Claude Science 版本")
		}
		if match[1] == supportedVersion {
			return nil
		}
		if !canUpgrade(match[1]) {
			return errors.New("WSL 中的版本无法识别或高于 " + supportedVersion + "，不会覆盖")
		}
		active, statusErr := Running(ctx, run, name)
		if statusErr != nil || active == nil || *active {
			return errors.New("请先停止 WSL 中的 Claude Science 后台")
		}
	} else if _, err := inDistro(ctx, run, name, noManagedCLI); err != nil {
		return errors.New("无法核实 WSL 中的现有安装，已停止替换")
	}
	if _, err := inDistro(ctx, upload, name, installCLI); err != nil {
		return fmt.Errorf("Claude Science 安装失败：%w", err)
	}
	out, err = inDistro(ctx, run, name, probe)
	if err != nil {
		return fmt.Errorf("Claude Science 版本验证失败：%w", err)
	}
	if match := version.FindStringSubmatch(strings.TrimSpace(string(out))); match == nil || match[1] != supportedVersion {
		return errors.New("安装后未检测到所需的 Claude Science 版本")
	}
	return nil
}

// Stop stops Claude Science in the selected distro and confirms it is idle.
func Stop(ctx context.Context, run Run, name string) error {
	if err := requireRegistered(ctx, run, name); err != nil {
		return err
	}
	active, err := Running(ctx, run, name)
	if err != nil || !*active {
		return err
	}
	_, stopErr := inDistro(ctx, run, name, pathSetup+`exec claude-science stop`)
	active, err = Running(ctx, run, name)
	if err != nil {
		return errors.Join(stopErr, err)
	}
	if *active {
		return errors.Join(stopErr, errors.New("Claude Science is still running in the selected distro"))
	}
	return nil
}
