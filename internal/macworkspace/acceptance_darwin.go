//go:build e2e

package macworkspace

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

// FinishTest waits only for the process created by this acceptance run.
func FinishTest(layout Layout) error { return workspaceChildren.finishTest(layout) }

// Only available in the isolated automation build. Use the same signature,
// activity and generation checks for cleanup as the actual launcher.
func AcceptanceControl(op, source string) (any, error) {
	ack := map[string]bool{"ok": true}
	if op == "source" {
		_, err := verifySource(source)
		return ack, err
	}
	if op != "status" && op != "stop" {
		return nil, errors.New("invalid operation")
	}
	layout, err := UserLayout()
	if err != nil {
		return nil, err
	}
	if _, err := installedWorkspace(layout); errors.Is(err, os.ErrNotExist) {
		if op == "stop" {
			return ack, nil
		}
		return daemonStatus{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	app, _, err := verifiedWorkspace(layout)
	if err != nil {
		return nil, err
	}
	if op == "status" {
		return inspectDaemon(ctx, app, layout.Home)
	}
	// Fallback if Manager itself crashed. It can no longer spawn a child,
	// but an already exec'd CLI may still be initializing its lock.
	for {
		status, err := inspectDaemon(ctx, app, layout.Home)
		if err == nil && status.Running {
			return ack, shutdownWorkspace(ctx, app, layout.Home, status)
		}
		if active, check := science.AppRunning(app); check != nil || !active {
			return ack, errors.Join(err, check)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
