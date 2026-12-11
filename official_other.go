//go:build linux || windows

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const officialChannel = false

var noChannel = errors.New("此平台尚未配置经核实的 Claude Science 官方桌面发布源。自定义模型工作区可独立使用。")

func installedPath() string {
	var paths []string
	if runtime.GOOS == "windows" {
		for _, root := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")} {
			if root != "" {
				paths = append(paths, filepath.Join(root, "Claude Science", "ClaudeScience.exe"), filepath.Join(root, "Programs", "Claude Science", "ClaudeScience.exe"))
			}
		}
	} else {
		paths = []string{"/opt/Claude Science/claude-science", "/usr/bin/claude-science", "/usr/local/bin/claude-science"}
	}
	for _, p := range paths {
		if stat, err := os.Stat(p); err == nil && stat.Mode().IsRegular() {
			return p
		}
	}
	return ""
}
func checkOfficial(ctx context.Context, app string) (updateState, error) {
	return updateState{DetectedPath: app}, nil
}
func launchOriginal(string) error                                     { return noChannel }
func installOfficial(context.Context, string, string) (string, error) { return "", noChannel }
func restoreOfficial(string) (string, error)                          { return "", noChannel }
