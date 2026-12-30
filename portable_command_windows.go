package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/wsl"
	"golang.org/x/sys/windows"
)

// The tracked build instructions keep ordinary Go builds and tests usable
// before make wsl-relay has generated the private Windows payload.
//
//go:embed resources/wsl
var wslResources embed.FS

const relayAsset = "resources/wsl/manager-relay-linux-amd64"

// Only the two manager-generated positional arguments enter these fixed
// scripts. Never interpolate a distribution name, a path or a user message.
const relayPrelude = `set -eu
export PATH=/usr/bin:/bin
umask 077
uid=$(id -u)
test "$uid" -gt 0 && test "$(uname -m)" = x86_64 || exit 2
d="/tmp/cs-manager-relay-$1"
file="$d/relay"
expected=$2
owned() { test ! -L "$d" && test "$(stat -c '%u:%a' "$d")" = "$uid:700"; }
cleanup() { owned && rm -f -- "$file" && rmdir -- "$d" || :; }
check() { sum=$(sha256sum); test "${sum%% *}" = "$expected"; }
`

// Bound the lifetime of an unclaimed staging directory if Windows cannot
// start the second wsl.exe. The guard closes all pipes and exits on handoff.
const relayUpload = relayPrelude + `mkdir -m 700 -- "$d"
trap cleanup EXIT
(
  i=0
  while test "$i" -lt 60; do
    sleep 2
    test -d "$d" || exit 0
    i=$((i+1))
  done
  cleanup
) </dev/null >/dev/null 2>&1 &
set -C
cat > "$file"
check < "$file"
chmod 700 "$file"
trap - EXIT`

// Pin the inode, unlink it and verify the open file before execution. This
// leaves no installed binary behind even on abrupt disconnection. The
// protocol uses a fresh stdin/stdout pair, never the upload stream.
const relayExec = relayPrelude + `owned
trap cleanup EXIT
test -f "$file" && test ! -L "$file" || exit 3
exec 3< "$file"
cleanup
trap - EXIT
check < /proc/self/fd/3
exec /proc/self/fd/3`

func wslRelayCmd(ctx context.Context, system, distro, script, id, digest string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(system, "wsl.exe"), "--distribution", distro,
		"--exec", "/bin/sh", "-c", script, "cs-manager-relay", id, digest)
	cmd.Dir = system
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 2 * time.Second
	// Only wsl.exe needs the host profile. No WSLENV, Codex or API settings.
	cmd.Env = []string{"SystemRoot=" + filepath.Dir(system), "PATH=" + system}
	for _, key := range []string{"USERPROFILE", "LOCALAPPDATA", "TEMP", "TMP"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	return cmd
}

func relayCommand(ctx context.Context, distro string) (*exec.Cmd, error) {
	payload, err := wslResources.ReadFile(relayAsset)
	if err != nil || len(payload) == 0 {
		return nil, errors.New("此 Windows 构建缺少 WSL2 组件，请安装官方发布版或使用 make windows 构建。")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, errors.New("无法定位 Windows 系统目录。")
	}
	return prepareWSLRelay(ctx, system, distro, payload, runWSL, (*exec.Cmd).Run)
}

func prepareWSLRelay(ctx context.Context, system, distro string, payload []byte, list wsl.Run, send func(*exec.Cmd) error) (*exec.Cmd, error) {
	setup, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	names, err := wsl.List(setup, list)
	if err != nil || !slices.Contains(names, distro) {
		return nil, errors.New("请选择已注册的 WSL2 发行版。")
	}
	id, digest := rand.Text(), fmt.Sprintf("%x", sha256.Sum256(payload))
	upload := wslRelayCmd(setup, system, distro, relayUpload, id, digest)
	upload.Stdin = bytes.NewReader(payload)
	if err := send(upload); err != nil {
		if setup.Err() != nil {
			return nil, setup.Err()
		}
		return nil, errors.New("无法准备 WSL2 组件，请确认发行版使用普通用户、支持 x64 且 /tmp 可用。")
	}
	return wslRelayCmd(ctx, system, distro, relayExec, id, digest), nil
}
