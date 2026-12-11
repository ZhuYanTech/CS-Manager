package wsl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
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
const dependencies = `if command -v curl >/dev/null && command -v socat >/dev/null &&
    test -s /etc/ssl/certs/ca-certificates.crt &&
    test "$(dpkg-query -W -f='${db:Status-Status}' ca-certificates 2>/dev/null)" = installed &&
    bwrap_version=$(bwrap --version) && dpkg --compare-versions "${bwrap_version#bubblewrap }" ge 0.8; then
    echo ready
else
    echo missing
fi`
const installPackages = `export DEBIAN_FRONTEND=noninteractive
apt-get update && exec apt-get install -y --no-install-recommends curl ca-certificates bubblewrap socat`
const installCLI = ordinaryUser + ` || exit 1
set -eu
file=$(mktemp)
trap 'rm -f -- "$file"' EXIT
curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --output "$file" https://claude.ai/install-claude-science.sh
/bin/bash "$file" </dev/null`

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
func Deploy(ctx context.Context, run Run, name string) error {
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
			return errors.New("check that the distro provides curl, ca-certificates, bubblewrap >= 0.8, and socat before retrying")
		}
	}
	out, err := inDistro(ctx, run, name, probe)
	if err == nil && version.MatchString(strings.TrimSpace(string(out))) {
		return nil
	}
	if _, err := inDistro(ctx, run, name, installCLI); err != nil {
		return fmt.Errorf("run the Claude Science installer: %w", err)
	}
	out, err = inDistro(ctx, run, name, probe)
	if err != nil {
		return fmt.Errorf("verify Claude Science version: %w", err)
	}
	if !version.MatchString(strings.TrimSpace(string(out))) {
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
