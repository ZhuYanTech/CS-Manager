//go:build linux || windows

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxrelease"
	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

func openLinuxArchive(ctx context.Context, bundled string, report installReport) (io.ReadCloser, error) {
	if bundled != "" {
		return os.Open(bundled)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	const name = "operon-linux-x64"
	file, err := archiveCandidate(name, filepath.Join(root, "CS Manager", "archives", scienceVersion+"-"+scienceBuild, name), linuxArchiveSize)
	if err != nil {
		return nil, err
	}
	if file != "" {
		return os.Open(file)
	}
	if src, err := npmArchive(ctx, name, report); src != nil || err != nil {
		return src, err
	}
	return linuxrelease.OpenArchive(ctx, scienceBuild)
}

func stageLinux(ctx context.Context, f *os.File, report installReport) error {
	report = report.advancing()
	file, cleanup, err := bundledArchive(ctx, "operon-linux-x64", report.send)
	if err != nil {
		return err
	}
	defer cleanup()
	report.send(20, "正在准备官方安装包")
	in, err := openLinuxArchive(ctx, file, report)
	if err != nil {
		return err
	}
	defer in.Close()
	h := sha256.New()
	out := &installWriter{ctx: ctx, dest: io.MultiWriter(f, h), report: report, total: linuxArchiveSize}
	n, err := io.Copy(out, io.LimitReader(in, linuxArchiveSize+1))
	if err != nil {
		return err
	}
	if n != linuxArchiveSize || hex.EncodeToString(h.Sum(nil)) != workspaceassets.LinuxCLIHash {
		return errors.New("官方 Linux 安装包大小或 SHA-256 不匹配，已停止安装")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return f.Sync()
}
