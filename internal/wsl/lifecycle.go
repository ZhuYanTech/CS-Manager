package wsl

import (
	"context"
	"errors"
	"fmt"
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
	if err != nil {
		return nil, err
	}
	return distros(out), nil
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
	return errors.New("select a registered WSL2 distribution")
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
		return false, errors.New("could not determine distro prerequisites")
	}
}

// Deploy installs prerequisites and the official CLI for the distro's default user.
func Deploy(ctx context.Context, run Run, name string, upload Run) error {
	if err := requireRegistered(ctx, run, name); err != nil {
		return err
	}
	if _, err := inDistro(ctx, run, name, ordinaryUser); err != nil {
		return fmt.Errorf("open the selected distro, finish initial setup, and set a non-root default user before retrying: %w", err)
	}
	if _, err := inDistro(ctx, run, name, aptDistro); err != nil {
		return fmt.Errorf("deployment requires Debian or Ubuntu with apt: %w", err)
	}
	ready, err := prerequisites(ctx, run, name)
	if err != nil {
		return err
	}
	if !ready {
		if _, err := execute(ctx, run, "--distribution", name, "--user", "root", "--exec", "/bin/sh", "-c", installPackages); err != nil {
			return fmt.Errorf("install distro prerequisites with apt: %w", err)
		}
		ready, err = prerequisites(ctx, run, name)
		if err != nil {
			return err
		}
		if !ready {
			return errors.New("check that the distro provides ca-certificates, bubblewrap >= 0.8, and socat before retrying")
		}
	}
	out, err := inDistro(ctx, run, name, probe)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		match := version.FindStringSubmatch(strings.TrimSpace(string(out)))
		if match == nil {
			return errors.New("invalid version of the existing Claude Science CLI")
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
		return fmt.Errorf("run the Claude Science installer: %w", err)
	}
	out, err = inDistro(ctx, run, name, probe)
	if err != nil {
		return fmt.Errorf("verify Claude Science version: %w", err)
	}
	if match := version.FindStringSubmatch(strings.TrimSpace(string(out))); match == nil || match[1] != supportedVersion {
		return errors.New("installed Claude Science returned an invalid version")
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
