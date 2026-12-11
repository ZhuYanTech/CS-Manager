//go:build !linux

package main

import "errors"

func linuxAction(action, path string) error { return errors.New("此操作仅适用于 Linux") }
