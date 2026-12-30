package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// The digest is for the original arm64 ZIP, not an extracted or re-packed
// app. Trust neither a sidecar checksum nor a version supplied by a file.
const (
	officialArchiveBuild  = scienceBuild
	officialArchiveName   = "Claude-Science-Desktop-darwin-arm64.zip"
	officialArchiveURL    = releaseBase + officialArchiveBuild + "/" + officialArchiveName
	officialArchiveSize   = 207663498
	officialArchiveSHA256 = "c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb"
)

func officialArchivePath() (string, error) {
	support, err := workspaceSupportDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(support, "archives", pinnedVersion+"-"+officialArchiveBuild, officialArchiveName), nil
}

func copyPinnedArchive(ctx context.Context, dest io.Writer, src io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(dest, hash), io.LimitReader(src, officialArchiveSize+1))
	if err != nil {
		return fmt.Errorf("读取官方安装包失败：%w", err)
	}
	if n != officialArchiveSize || hex.EncodeToString(hash.Sum(nil)) != officialArchiveSHA256 {
		return errors.New("Claude Science 官方安装包 SHA-256 不匹配，已停止安装")
	}
	return ctx.Err()
}

func macArchiveCandidate() (string, error) {
	path, err := officialArchivePath()
	if err != nil {
		return "", err
	}
	return archiveCandidate(officialArchiveName, path, officialArchiveSize)
}

func copyOfficialArchive(ctx context.Context, dest io.Writer) error {
	path, err := macArchiveCandidate()
	if err != nil {
		return err
	}
	if path == "" {
		return os.ErrNotExist
	}
	return copyArchiveFile(ctx, path, dest)
}

// Never execute from the cache. Extract only the verified private copy.
func copyArchiveFile(ctx context.Context, path string, dest io.Writer) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("无法打开本地官方归档：%w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != officialArchiveSize {
		return errors.New("本地官方归档格式或大小异常，已停止安装")
	}
	return copyPinnedArchive(ctx, dest, f)
}

func stageOfficialArchive(ctx context.Context, r officialRelease, dest io.Writer) error {
	return stageMacArchive(ctx, r, dest, nil)
}

func stageMacArchive(ctx context.Context, r officialRelease, dest io.Writer, report installReport) error {
	if r.URL != officialArchiveURL || r.Version != pinnedVersion {
		return errors.New("官方归档与所选发布版本不匹配")
	}
	file, cleanup, err := bundledArchive(ctx, officialArchiveName, report.send)
	if err != nil {
		return err
	}
	defer cleanup()
	report.send(20, "正在准备官方安装包")
	if file != "" {
		return copyArchiveFile(ctx, file, dest)
	}
	err = copyOfficialArchive(ctx, dest)
	if r.fromArchive || !errors.Is(err, os.ErrNotExist) {
		return err
	}
	res, err := getRelease(ctx, officialArchiveURL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return copyPinnedArchive(ctx, dest, res.Body)
}
