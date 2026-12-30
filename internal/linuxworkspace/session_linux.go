package linuxworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

var (
	errProbeTimeout = errors.New("检查自定义后台状态超时，请重试。")
	errState        = errors.New("无法确认自定义后台的身份或运行状态。")
	errOffline      = errors.New("自定义后台未运行，请重新启动。")
	errSandbox      = errors.New("Linux 沙盒不可用，请检查 bubblewrap、socat 以及用户命名空间。")
)

type Session struct {
	mu            sync.Mutex
	home, runtime string
	lease         *os.File
	server        *http.Server
}

func Open(ctx context.Context, source, model, provider string, bootstrap, adapter []byte, handler http.Handler) (*Session, error) {
	if handler == nil {
		return nil, errors.New("未配置模型服务。")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s, err := acquire()
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			s.Close()
		}
	}()
	if err := s.prepareHome(); err != nil {
		return nil, err
	}
	files, err := s.payload(source, model, provider, bootstrap, adapter)
	if err != nil {
		return nil, err
	}
	if err := s.publish(ctx, files); err != nil {
		return nil, err
	}
	if err := s.listen(provider, handler); err != nil {
		return nil, err
	}
	if err := s.start(ctx); err != nil {
		return nil, err
	}
	ready = true
	return s, nil
}

func (s *Session) listen(provider string, handler http.Handler) error {
	if !hashPattern.MatchString(provider) {
		return errStorage
	}
	path := filepath.Join(s.home, ".model-"+provider[:16])
	if st, err := os.Lstat(path); err == nil {
		if !owned(st) || st.Mode()&os.ModeSocket == 0 {
			return errStorage
		}
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			conn.Close()
			return errBusy
		}
		if !errors.Is(err, syscall.ECONNREFUSED) || os.Remove(path) != nil {
			return errStorage
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errStorage
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return errors.New("无法建立自定义模式的私有模型服务。")
	}
	if os.Chmod(path, 0600) != nil {
		listener.Close()
		return errStorage
	}
	mux := http.NewServeMux()
	for _, pattern := range []string{"GET /v1/models", "POST /v1/messages", "POST /v1/messages/count_tokens"} {
		mux.Handle(pattern, handler)
	}
	s.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go s.server.Serve(listener)
	return nil
}

// Closing a Manager window or losing the WSL pipe must not kill the user's
// running work. A later Open with the same verified release can reconnect.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server != nil {
		s.server.Close()
		s.server = nil
	}
	if s.lease != nil {
		s.lease.Close()
		s.lease = nil
	}
}

func (s *Session) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, filepath.Join(s.runtime, executable), args...)
	cmd.Dir = s.home
	cmd.Env = []string{"HOME=" + s.home, "CS_MANAGER_HOME_ROOT=" + filepath.Dir(s.home), "TMPDIR=" + filepath.Join(s.home, "tmp"),
		"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C.UTF-8", "NO_COLOR=1",
		"XDG_CONFIG_HOME=" + filepath.Join(s.home, "config"), "XDG_CACHE_HOME=" + filepath.Join(s.home, "cache"), "XDG_DATA_HOME=" + filepath.Join(s.home, "share"),
		"OPERON_DISABLE_TELEMETRY=1", "OPERON_DISABLE_NONESSENTIAL_TRAFFIC=1", "OPERON_DISABLE_WIRE_LIVENESS=1"}
	cmd.WaitDelay = time.Second
	return cmd
}

type status struct {
	Running   *bool
	PID, Port int
	Started   string `json:"started_at"`
	Daemon    struct {
		DataDir       string `json:"data_dir"`
		Token         bool   `json:"require_token"`
		Skip          *bool  `json:"skip_approvals"`
		Sandbox       bool   `json:"sandbox_active"`
		Boot          string
		Frames        *int `json:"active_frames"`
		Conversations *int `json:"active_conversations"`
	}
}

func (s *Session) status(ctx context.Context) (status, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := s.command(ctx, "status").Output()
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return status{}, errProbeTimeout
	}
	var v status
	if err != nil || len(raw) > 64<<10 || json.Unmarshal(raw, &v) != nil || v.Running == nil {
		return status{}, errState
	}
	if !*v.Running {
		return v, nil
	}
	d := v.Daemon
	if v.PID < 2 || v.Port < 1 || v.Port > 65535 || v.Started == "" || d.Boot != "serving" ||
		!d.Token || d.Skip == nil || *d.Skip || d.DataDir != filepath.Join(s.home, ".claude-science") ||
		d.Frames == nil || d.Conversations == nil || *d.Frames < 0 || *d.Conversations < 0 {
		return status{}, errState
	}
	cli, err := os.Readlink("/proc/" + strconv.Itoa(v.PID) + "/exe")
	if err != nil || cli != filepath.Join(s.runtime, executable) {
		return status{}, errState
	}
	return v, nil
}

func (s *Session) start(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 80*time.Second)
	defer cancel()
	v, err := s.status(ctx)
	// On a cold start a slow filesystem can delay the very first CLI
	// process. Retry only a timed-out read. A failed identity check is final.
	if errors.Is(err, errProbeTimeout) && ctx.Err() == nil {
		v, err = s.status(ctx)
	}
	if err != nil || *v.Running {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := s.command(context.Background(), "serve", "--no-browser", "--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() != nil {
		return errors.New("无法启动 Linux 自定义后台。")
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("自定义后台启动超时或已取消，请重新连接。")
		case <-done:
			return errors.New("自定义后台启动失败，请检查 Linux 沙盒及系统依赖。")
		case <-ticker.C:
			if _, err := os.Lstat(filepath.Join(s.home, ".claude-science/operon.lock")); err != nil {
				continue
			}
			if current, err := s.status(ctx); err == nil && *current.Running {
				return nil
			}
		}
	}
}

func (s *Session) URL(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lease == nil {
		return "", errOffline
	}
	if _, err := verify(s.runtime); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	before, err := s.status(ctx)
	if err != nil {
		return "", err
	}
	if !*before.Running {
		return "", errOffline
	}
	if !before.Daemon.Sandbox {
		return "", errSandbox
	}
	raw, err := s.command(ctx, "url").Output()
	if err != nil || len(raw) > 16<<10 {
		return "", errURL
	}
	after, err := s.status(ctx)
	if err != nil || !*after.Running || !after.Daemon.Sandbox || before.PID != after.PID || before.Port != after.Port || before.Started != after.Started {
		return "", errState
	}
	return checkedURL(string(raw), before.Port)
}

func (s *Session) Stop(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lease == nil {
		return errOffline
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if _, err := verify(s.runtime); err != nil {
		return err
	}
	v, err := s.status(ctx)
	if err != nil || !*v.Running {
		return err
	}
	if *v.Daemon.Frames != 0 || *v.Daemon.Conversations != 0 {
		return errors.New("自定义后台仍有活动任务，请在任务结束后再停止。")
	}
	// Use the native stop command. Never signal a PID from a file.
	_ = s.command(ctx, "stop").Run()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		if current, err := s.status(ctx); err == nil {
			if !*current.Running {
				return nil
			}
			if current.PID != v.PID || current.Started != v.Started {
				return errState
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("未能确认自定义后台已停止，请稍后重试。")
		case <-ticker.C:
		}
	}
}

// Stop recovers a detached backend even when no subscription is available.
func Stop(ctx context.Context) error {
	s, err := acquire()
	if err != nil {
		return err
	}
	defer s.Close()
	if _, err := os.Lstat(s.runtime); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := s.prepareHome(); err != nil {
		return err
	}
	return s.Stop(ctx)
}
