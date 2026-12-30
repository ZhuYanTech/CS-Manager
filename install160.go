package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Both native and custom launches use the last supported standalone build.
const (
	scienceVersion   = "0.1.76"
	installSucceeded = "Claude Science 已安装"
	scienceBuild     = "806773b6"
)

type installReport func(percent int, detail string)

func (report installReport) send(percent int, detail string) {
	if report != nil {
		report(percent, detail)
	}
}

// A second source may restart the transfer from byte zero. The same callback
// is also used to verify the staged bytes before publishing the installation.
func (report installReport) advancing() installReport {
	highest := 0
	return func(percent int, detail string) {
		highest = max(highest, percent)
		report.send(highest, detail)
	}
}

type installWriter struct {
	ctx            context.Context
	dest           io.Writer
	report         installReport
	total, written int64
	last           int
}

func (w *installWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.dest.Write(p)
	w.written += int64(n)
	percent := 20 + int(60*min(w.written, w.total)/w.total)
	if percent > w.last {
		w.report.send(percent, "正在获取并校验 Claude Science "+scienceVersion)
		w.last = percent
	}
	return n, err
}

// The npm launcher supplies its assets directory. An operator may also place
// the original archive in the per-user support directory for offline installs.
// Neither location supplies the expected checksum or is ever executed in place.
func archiveCandidate(name, fallback string, size int64) (string, error) {
	paths := []string{fallback}
	if dir := os.Getenv("CS_MANAGER_ASSETS"); filepath.IsAbs(dir) {
		paths = append([]string{filepath.Join(dir, name)}, paths...)
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() != size {
			return "", errors.New("本地官方归档格式或大小异常，已停止安装")
		}
		return path, nil
	}
	return "", nil
}
