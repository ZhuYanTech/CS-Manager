//go:build !windows

package main

import "errors"

func setupWindows(string, string, func(string)) (string, error) {
	return "", errors.New("WSL2 初始化仅适用于 Windows")
}
func stopWindows(string) error { return errors.New("WSL2 后台管理仅适用于 Windows") }
