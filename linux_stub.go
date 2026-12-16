//go:build !linux

package main

import (
	"context"
	"errors"
)

func linuxAction(action, path string) error                   { return errors.New("此操作仅适用于 Linux") }
func linuxStatus(context.Context, string, string) updateState { return updateState{} }
