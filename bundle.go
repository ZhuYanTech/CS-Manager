package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Each supported host needs only its own original payload. WSL uses Linux x64.
// The expected hash lives in the binary, independent of the downloaded data.
func bundledArchive(ctx context.Context, file string, report func(int, string)) (string, func(), error) {
	noop := func() {}
	assets := os.Getenv("CS_MANAGER_ASSETS")
	if !filepath.IsAbs(assets) {
		return "", noop, nil
	}
	var target, digest string
	var size int64
	switch file {
	case "Claude-Science-Desktop-darwin-arm64.zip":
		target, size, digest = "darwin-arm64", 207663498, "c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb"
	case "operon-linux-x64":
		target, size, digest = "linux-x64", 170195120, "f13ccc0e22d92983f5fbf558360cd213cd8629694f00565aa09e281d03f058a0"
	default:
		return "", noop, errors.New("未知安装包")
	}
	root := filepath.Join(assets, "runtime")
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return "", noop, nil
	}
	dir := filepath.Join(root, target)
	const partSize int64 = 48 << 20
	count := (size + partSize - 1) / partSize
	contents, err := os.ReadDir(dir)
	invalid := errors.New("内置安装包缺失或校验失败，请重新安装 CS Manager")
	if err != nil || int64(len(contents)) != count {
		return "", noop, invalid
	}
	tmp, err := os.MkdirTemp("", "cs-manager-install-*")
	if err != nil {
		return "", noop, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	path := filepath.Join(tmp, file)
	err = func() error {
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		defer dst.Close()
		h := sha256.New()
		for i, entry := range contents {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := min(partSize, size-int64(i)*partSize)
			info, e := entry.Info()
			if e != nil || entry.Name() != fmt.Sprintf("%02d.part", i) || !info.Mode().IsRegular() || info.Size() != n {
				return invalid
			}
			if report != nil {
				report(12+7*i/len(contents), "正在读取内置安装包")
			}
			src, e := os.Open(filepath.Join(dir, entry.Name()))
			if e != nil {
				return e
			}
			_, e = io.CopyN(io.MultiWriter(dst, h), src, n)
			src.Close()
			if e != nil {
				return e
			}
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != digest {
			return invalid
		}
		return dst.Close()
	}()
	if err != nil {
		cleanup()
		return "", noop, err
	}
	return path, cleanup, nil
}
