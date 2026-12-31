package macworkspace

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/ownedfile"
)

// A lock record is a hint, never authority to signal a process. A live CLI
// holds a shared lease from bootstrap through exit. Only recover abandoned
// records while excluding both startup and replacement of this runtime.
func confirmWorkspaceStopped(ctx context.Context, cli, home string) error {
	root := filepath.Join(home, ".claude-science")
	for _, dir := range []string{home, root} {
		if err := checkPrivateDir(dir); err != nil {
			return err
		}
	}
	lease, err := lockWorkspace(home)
	if err != nil {
		return err
	}
	defer lease.Close()
	lockPath, socketPath := filepath.Join(root, "operon.lock"), filepath.Join(root, "daemon.sock")
	lock, lockErr := os.Lstat(lockPath)
	socket, socketErr := os.Lstat(socketPath)
	if errors.Is(lockErr, os.ErrNotExist) && errors.Is(socketErr, os.ErrNotExist) {
		return nil
	}
	if lockErr != nil && !errors.Is(lockErr, os.ErrNotExist) {
		return lockErr
	}
	if socketErr != nil && !errors.Is(socketErr, os.ErrNotExist) {
		return socketErr
	}
	uncertain := errors.New("无法确认原工作区已退出，已保留现场，请稍后刷新")
	if lock != nil && (!ownedfile.Regular(lock) || lock.Size() > 16<<10) {
		return uncertain
	}
	// Look up the executable itself, independently of a possibly corrupt PID.
	// Only a clean 'no matching files' from lsof is evidence of absence.
	check := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-d", "txt", "-Fp", "--", cli)
	out, err := check.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0 || ctx.Err() != nil {
		return uncertain
	}
	if socket != nil {
		if socket.Mode()&os.ModeSocket == 0 || int(socket.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			return uncertain
		}
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socketPath)
		if err == nil {
			conn.Close()
			return uncertain
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return uncertain
		}
	}
	// Recheck identities after the external probes. Never follow links or
	// replace an existing backup. Only these two ephemeral entries can move.
	for path, before := range map[string]os.FileInfo{lockPath: lock, socketPath: socket} {
		now, err := os.Lstat(path)
		if before == nil && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if before == nil || err != nil || !os.SameFile(before, now) || before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime()) {
			return uncertain
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if lock != nil {
		backup, err := os.MkdirTemp(root, ".stale-")
		if err != nil {
			return err
		}
		if err := os.Rename(lockPath, filepath.Join(backup, "operon.lock.bak")); err != nil {
			_ = os.Remove(backup)
			return err
		}
	}
	if socket != nil {
		return os.Remove(socketPath)
	}
	return nil
}
