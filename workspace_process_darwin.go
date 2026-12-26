package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// Serialize child creation with teardown. A child exists from Start through
// Wait, including before operon.lock appears and after it disappears.
type workspaceProcesses struct {
	mu      sync.Mutex
	closing bool
	child   *os.Process
	exited  chan struct{}
}

var workspaceChildren = &workspaceProcesses{}

func (p *workspaceProcesses) start(cmd *exec.Cmd) (<-chan struct{}, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing {
		return nil, context.Canceled
	}
	if p.child != nil {
		return nil, errors.New("工作区进程正在启动或退出，请稍后重试")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	p.child, p.exited = cmd.Process, done
	go func() {
		_ = cmd.Wait()
		p.mu.Lock()
		p.child = nil
		close(done)
		p.mu.Unlock()
	}()
	return done, nil
}

// Only isolated tests call this. The regular Manager deliberately leaves
// the daemon running on exit. Never signal a PID obtained from a lock file.
func (p *workspaceProcesses) finishTest(layout workspaceLayout) error {
	p.mu.Lock()
	p.closing = true
	child, done := p.child, p.exited
	p.mu.Unlock()
	if child == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	app := bundlePath(layout)
	status, err := waitForWorkspace(ctx, app, layout.home, done)
	if err == nil && status.PID == child.Pid {
		_ = shutdownWorkspace(ctx, app, layout.home, status)
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	}
	// A stuck startup or failed test can leave a synthetic request in flight.
	// Only the direct child of this test is eligible for forced termination.
	_ = child.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = child.Kill()
		<-done
	}
	return errors.New("隔离测试后台未能正常退出，已回收测试子进程")
}
