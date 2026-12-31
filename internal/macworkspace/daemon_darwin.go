package macworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/ownedfile"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func workspaceEnv(home, accountHome string) []string {
	path := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	return []string{
		"HOME=" + home,
		"USER=" + fmt.Sprint(os.Getuid()),
		"LOGNAME=" + fmt.Sprint(os.Getuid()),
		"PATH=" + path,
		"LANG=en_US.UTF-8",
		"TMPDIR=" + filepath.Join(home, "tmp"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, "share"),
		"CS_MANAGER_HOME_ROOT=" + filepath.Dir(home),
		"CS_MANAGER_ACCOUNT_HOME=" + accountHome,
		"OPERON_DISABLE_TELEMETRY=1",
		"OPERON_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"OPERON_DISABLE_WIRE_LIVENESS=1",
		"NO_COLOR=1",
	}
}

func workspaceCommand(ctx context.Context, cli, home string, args ...string) (*exec.Cmd, error) {
	// Python helpers launched without HOME resolve ~ from the uid. The sandbox
	// must protect that directory even if the launcher inherited another HOME.
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) || filepath.Clean(account.HomeDir) == "/" {
		return nil, errors.New("无法确定 macOS 账户主目录，未启动工作区")
	}
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = home
	cmd.Env = workspaceEnv(home, account.HomeDir)
	cmd.WaitDelay = time.Second
	return cmd, nil
}

type daemonStatus struct {
	Running             bool   `json:"running"`
	Port                int    `json:"port"`
	ActiveFrames        *int   `json:"active_frames"`
	ActiveConversations *int   `json:"active_conversations"`
	PID                 int    `json:"pid"`
	StartedAt           string `json:"started_at"`
	DataDir             string `json:"data_dir"`
	Boot                string `json:"boot"`
}

type daemonLock struct {
	PID          int    `json:"pid"`
	Port         int    `json:"port"`
	StartedAt    string `json:"started_at"`
	RequireToken bool   `json:"require_token"`
	Sock         string `json:"sock"`
}

var errInvalidDaemonLock = errors.New("守护进程凭据无效")

func workspaceLock(root string) (daemonLock, error) {
	var lock daemonLock
	// The CLI can create this status file with mode 0644 inside its private root.
	lockBytes, err := ownedfile.Read(filepath.Join(root, "operon.lock"), 16<<10, false)
	if err != nil {
		return lock, err
	}
	if json.Unmarshal(lockBytes, &lock) != nil || lock.PID < 2 || lock.PID > 1<<31-1 || lock.Port < 1 || lock.Port > 65535 ||
		lock.StartedAt == "" || !lock.RequireToken || lock.Sock != filepath.Join(root, "daemon.sock") {
		return lock, errInvalidDaemonLock
	}
	return lock, nil
}

// Both the CLI and its detached child keep a shared flock until exit. Take
// the matching exclusive lock before replacing the workspace, even if the
// daemon has already removed operon.lock during shutdown.
func lockWorkspace(home string) (*os.File, error) {
	path := filepath.Join(home, ".claude-science-maintenance.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !ownedfile.Regular(info) || info.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, errors.New("工作区维护锁的类型、所有者或权限异常")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("工作区正在使用或更新，请稍后重试")
	}
	return f, nil
}

// Older builds invoke their own interpreter even for `status`. Never execute
// a previous candidate to decide whether it is safe to upgrade it.
func inspectDaemon(ctx context.Context, app, home string) (daemonStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var live daemonStatus
	root := filepath.Join(home, ".claude-science")
	cli, err := science.BundledCLI(app)
	if err != nil {
		return live, err
	}
	lock, err := workspaceLock(root)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, errInvalidDaemonLock) {
		return live, confirmWorkspaceStopped(ctx, cli, home)
	}
	if err != nil {
		return live, err
	}
	check := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(lock.PID), "-Ffn", "-d", "txt", "--", cli)
	out, err := check.Output()
	if err != nil || !strings.Contains(string(out), "ftxt\n") || !strings.Contains(string(out), "n"+cli+"\n") {
		// An old PID may now belong to a completely unrelated process.
		return live, confirmWorkspaceStopped(ctx, cli, home)
	}
	port := strconv.Itoa(lock.Port)
	check = exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-Fpn", "-iTCP:"+port, "-sTCP:LISTEN")
	out, err = check.Output()
	if err != nil || !strings.Contains(string(out), "n127.0.0.1:"+port+"\n") {
		return live, errors.New("守护进程回环监听地址不匹配")
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "p") && line != "p"+strconv.Itoa(lock.PID) {
			return live, errors.New("守护进程端口归属不明")
		}
		if strings.HasPrefix(line, "n") && line != "n127.0.0.1:"+port && line != "n[::1]:"+port {
			return live, errors.New("守护进程监听地址超出回环范围")
		}
	}
	addr := "127.0.0.1:" + port
	session := workspaceSession{workspaceHTTP("tcp4", addr), "http://" + addr}
	code, data, err := session.request(ctx, http.MethodGet, "/daemon/status", "", nil)
	if err != nil || code != http.StatusOK || len(data) > 32<<10 || json.Unmarshal(data, &live) != nil {
		return live, errors.New("守护进程状态不可用")
	}
	live.Running = true
	if !matchesDaemon(live, lock) || live.DataDir != root || live.Boot != "serving" || live.ActiveFrames == nil || live.ActiveConversations == nil || *live.ActiveFrames < 0 || *live.ActiveConversations < 0 {
		return daemonStatus{}, errors.New("守护进程状态与凭据不匹配")
	}
	return live, nil
}

func legacyDesktopPID(app string) (int, error) {
	if filepath.Ext(app) != ".app" {
		return 0, nil
	}
	out, err := exec.Command("/bin/ps", "-U", strconv.Itoa(os.Getuid()), "-ww", "-o", "pid=,comm=").Output()
	if err != nil {
		return 0, err
	}
	executable := filepath.Join(app, "Contents/MacOS/ClaudeScience")
	pid := 0
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || strings.Join(fields[1:], " ") != executable {
			continue
		}
		value, parseErr := strconv.Atoi(fields[0])
		if parseErr != nil || (pid != 0 && pid != value) {
			return 0, errors.New("桌面进程不唯一")
		}
		pid = value
	}
	if pid == 0 {
		return 0, nil
	}
	check := exec.Command("/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-Ffn", "-d", "txt", "--", executable)
	if result, err := check.Output(); err != nil || !strings.Contains(string(result), "ftxt\n") || !strings.Contains(string(result), "n"+executable+"\n") {
		return 0, errors.New("桌面进程身份无法验证")
	}
	return pid, nil
}

func legacyDesktopRunning(app string) (bool, error) {
	pid, err := legacyDesktopPID(app)
	return pid != 0, err
}

func Inspect(ctx context.Context, p Prefs) (State, error) {
	unknown := State{Unknown: true}
	layout, err := UserLayout()
	if err != nil {
		return unknown, err
	}
	app, receipt, err := verifiedWorkspace(layout)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return unknown, err
	}
	status, err := inspectDaemon(ctx, app, layout.Home)
	if err != nil {
		return unknown, err
	}
	desktop, err := legacyDesktopRunning(app)
	if err != nil {
		return unknown, err
	}
	return State{
		Configured: receipt.matchesWorkspace(p, science.PinnedSource()),
		Running:    status.Running || desktop,
		Model:      receipt.Model,
	}, nil
}

// Access the existing verified daemon only, even when the launcher contains
// an unfinished draft for a different model.
func RunningLink(ctx context.Context, saved Prefs) (string, error) {
	layout, err := UserLayout()
	if err != nil {
		return "", err
	}
	app, receipt, err := verifiedWorkspace(layout)
	if err != nil || !receipt.matchesWorkspace(saved, science.PinnedSource()) {
		return "", errors.New("当前工作区与已保存配置不符，请刷新状态")
	}
	status, err := inspectDaemon(ctx, app, layout.Home)
	if err != nil || !status.Running {
		return "", errors.New("未检测到正在运行的工作区，请重新启动")
	}
	return workspaceLink(ctx, status)
}

// Window and browser each receive a new one-time link from the same daemon.
func Launch(ctx context.Context, app string, layout Layout, model string) (string, State, error) {
	state := State{Configured: true, Model: model}
	status, err := startWorkspace(ctx, app, layout.Home)
	if err != nil {
		state.Unknown = true
		return "", state, err
	}
	state.Running = true
	target, err := workspaceLink(ctx, status)
	return target, state, err
}

func startWorkspace(ctx context.Context, app, home string) (daemonStatus, error) {
	cli, err := science.BundledCLI(app)
	if err != nil {
		return daemonStatus{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	status, err := inspectDaemon(ctx, app, home)
	if err != nil || status.Running {
		return status, err
	}
	// Let Go create a separate session instead of booting the CLI twice via
	// --detached. Only the readiness wait belongs to the launch request.
	logs := filepath.Join(home, ".claude-science", "logs")
	if err := ensurePrivateDir(logs); err != nil {
		return status, err
	}
	log, err := os.OpenFile(filepath.Join(logs, "spawn.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return status, err
	}
	defer log.Close()
	if info, err := log.Stat(); err != nil || !ownedfile.Regular(info) || info.Mode().Perm()&0077 != 0 {
		return status, errors.New("后台日志文件类型、所有者或权限异常")
	}
	cmd, err := workspaceCommand(context.Background(), cli, home, "serve", "--no-browser", "--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0")
	if err != nil {
		return status, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stderr = log
	if err := ctx.Err(); err != nil {
		return status, err
	}
	exited, err := workspaceChildren.start(cmd)
	if err != nil {
		return status, fmt.Errorf("无法启动工作区后台：%w", err)
	}
	status, err = waitForWorkspace(ctx, app, home, exited)
	if err != nil && ctx.Err() != nil {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	return status, err
}

// A non-nil child channel means startup. While waiting for shutdown the only
// signal of completion is the release of the daemon's maintenance lock.
func waitForWorkspace(ctx context.Context, app, home string, exited <-chan struct{}) (daemonStatus, error) {
	starting := exited != nil
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	for {
		// Before the lock appears there is no listener to inspect. In particular
		// don't contend for the child's startup lease while it is initializing.
		if _, err := os.Lstat(filepath.Join(home, ".claude-science", "operon.lock")); !starting || err == nil {
			if status, err := inspectDaemon(ctx, app, home); err == nil && status.Running == starting {
				return status, nil
			}
		}
		select {
		case <-exited:
			// Another launcher may have won the data-dir lock.
			if status, err := inspectDaemon(ctx, app, home); err == nil && status.Running {
				return status, nil
			}
			return daemonStatus{}, errors.New("后台启动失败，请检查工作区日志后重试")
		case <-ctx.Done():
			return daemonStatus{}, errors.New("等待工作区状态变化超时，请刷新状态")
		case <-ticker.C:
		}
	}
}

func Stop(ctx context.Context) error {
	layout, err := UserLayout()
	if err != nil {
		return err
	}
	app, _, err := verifiedWorkspace(layout)
	if err != nil {
		return err
	}
	status, err := inspectDaemon(ctx, app, layout.Home)
	if err != nil {
		return err
	}
	if desktop, err := legacyDesktopRunning(app); err != nil {
		return err
	} else if desktop {
		return errors.New("请先关闭此工作区以前打开的独立桌面窗口")
	}
	if !status.Running {
		return nil
	}
	return shutdownWorkspace(ctx, app, layout.Home, status)
}
