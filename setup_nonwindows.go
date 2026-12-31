//go:build !windows

package main

import (
	"context"
	"errors"
)

func checkWindows(context.Context, string, installReport) (updateState, error) {
	return updateState{}, errors.New("WSL2 仅适用于 Windows")
}

func stopWindows(string) error { return errors.New("WSL2 后台管理仅适用于 Windows") }
