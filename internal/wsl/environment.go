package wsl

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

const inspect = `if ! ( ` + aptDistro + ` ); then echo unsupported
elif ! ` + ordinaryUser + `; then echo user
else
` + dependencies + `
fi`

var ubuntuName = regexp.MustCompile(`(?i)^Ubuntu(-[0-9]{2}\.[0-9]{2})?$`)

// CanInitialize limits automatic account creation to Ubuntu's standard names.
// The privileged script also verifies the actual distribution before writing.
func CanInitialize(name string) bool { return ubuntuName.MatchString(name) }

// Account is scoped to one registered distro and one operation. The zero value
// uses the existing default. No process-global user setting or cached UID.
type Account struct{ managedDistro string }

func (a Account) Args(args ...string) []string {
	if a.managedDistro != "" && len(args) >= 3 && args[0] == "--distribution" && args[1] == a.managedDistro && args[2] == "--exec" {
		return append([]string{"--distribution", a.managedDistro, "--user", "csmanager"}, args[2:]...)
	}
	return args
}

func (a Account) Bind(run Run) Run {
	if a.managedDistro == "" {
		return run
	}
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return run(ctx, a.Args(args...)...)
	}
}

// Check the identity and home before using an explicit account. Never adopt
// an unrelated account with the same name, even after a failed installation.
const managedIdentity = `uid=$(id -u) && test "$uid" -ge 1000 && test "$uid" -lt 65534 &&
test "$HOME" = /home/csmanager && test ! -L "$HOME" &&
test "$(stat -c %u "$HOME")" = "$uid" && test -w "$HOME" &&
awk -F: -v uid="$uid" '$1=="csmanager" && $3==uid && $5=="CS Manager" && $6=="/home/csmanager" && $7=="/bin/bash" {ok=1} END {exit !ok}' /etc/passwd || exit 1
`

func inspectAs(ctx context.Context, run Run, name, script string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := inDistro(ctx, run, name, script)
	if err == nil {
		switch state := strings.TrimSpace(string(out)); state {
		case "ready", "missing", "user", "unsupported":
			return state
		}
	}
	return "unavailable"
}

// Resolve is read-only. A root default, a missing default UID or an older
// WSL without --manage must not prevent resuming a completed user setup.
func Resolve(ctx context.Context, run Run, name string) (string, Account) {
	state := inspectAs(ctx, run, name, inspect)
	if (state == "user" || state == "unavailable") && CanInitialize(name) {
		account := Account{name}
		if managed := inspectAs(ctx, account.Bind(run), name, managedIdentity+inspect); managed == "ready" || managed == "missing" {
			return managed, account
		}
	}
	return state, Account{}
}

// Runtime checks the registration before executing anything inside the distro.
func Runtime(ctx context.Context, run Run, name string) (Account, error) {
	if err := requireRegistered(ctx, run, name); err != nil {
		return Account{}, err
	}
	state, account := Resolve(ctx, run, name)
	if state != "ready" && state != "missing" {
		return Account{}, errors.New("无法验证 Linux 普通用户，请重试环境准备")
	}
	return account, nil
}

// Never change someone else's password, home, privileges or default user.
// useradd writes the marker as part of the passwd entry, so retrying after
// interruption does not create a second account.
const createUser = `set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
. /etc/os-release
test "$ID" = ubuntu || exit 1
command -v apt-get >/dev/null
command -v dpkg >/dev/null
test -x /bin/bash
if getent passwd csmanager >/dev/null; then
  echo conflict
  exit 1
fi
if test -e /home/csmanager || test -L /home/csmanager; then
  echo conflict
  exit 1
fi
useradd --create-home --home-dir /home/csmanager --shell /bin/bash --comment 'CS Manager' --password '!' csmanager
if awk -F: '$1!="csmanager" && $3>=1000 && $3<65534 {exit 1}' /etc/passwd; then echo sole; fi`

func Initialize(ctx context.Context, run Run, name string, fresh bool, legacyDefault func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := requireRegistered(ctx, run, name); err != nil {
		return err
	}
	state, _ := Resolve(ctx, run, name)
	if state == "ready" || state == "missing" {
		return nil
	}
	if state == "unsupported" {
		return errors.New("请选择支持 apt 的 Ubuntu 或 Debian 发行版")
	}
	if !CanInitialize(name) {
		return errors.New("所选发行版没有可用的普通用户，请选择 Ubuntu 24.04 自动准备")
	}
	out, err := execute(ctx, run, "--distribution", name, "--user", "root", "--exec", "/bin/sh", "-c", createUser)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.TrimSpace(string(out)) == "conflict" {
			return errors.New("Ubuntu 中已有同名账户或目录，已保留原数据。请重新检测或选择其他发行版")
		}
		return errors.New("无法自动初始化 Ubuntu，请检查 WSL2 和虚拟化是否正常后重试")
	}
	account := Account{name}
	if state = inspectAs(ctx, account.Bind(run), name, managedIdentity+inspect); state != "ready" && state != "missing" {
		return errors.New("Ubuntu 用户验证未通过，请重试环境准备")
	}
	// On a clean install, also configure the default for standalone use.
	// CS Manager can run explicitly as csmanager if either method is absent.
	if fresh && name == "Ubuntu-24.04" && strings.TrimSpace(string(out)) == "sole" {
		if _, err := execute(ctx, run, "--manage", name, "--set-default-user", "csmanager"); err != nil && ctx.Err() == nil {
			_ = legacyDefault(ctx)
		}
	}
	return ctx.Err()
}
