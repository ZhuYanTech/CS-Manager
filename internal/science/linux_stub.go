//go:build !linux

package science

import (
	"context"
	"errors"
)

func LinuxAction(action, path string) error             { return errors.New("此操作仅适用于 Linux") }
func LinuxStatus(context.Context, string, string) State { return State{} }
