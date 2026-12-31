//go:build !windows

package science

import (
	"context"
	"errors"
)

func CheckWindows(context.Context, string, InstallReport) (State, error) {
	return State{}, errors.New("WSL2 仅适用于 Windows")
}

func StopWindows(string) error { return errors.New("WSL2 后台管理仅适用于 Windows") }
