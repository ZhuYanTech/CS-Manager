//go:build linux || darwin

package main

import (
	"errors"
	"io"
	"os"
	"syscall"
)

func subscriptionOutput(path string) ([]byte, error) { return readOwnedFile(path, 8<<20, false) }

func ownedRegularFile(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && int(stat.Uid) == os.Getuid() && stat.Nlink == 1
}

func readOwnedFile(path string, max int64, private bool) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !ownedRegularFile(info) || private && info.Mode().Perm()&0077 != 0 || info.Size() > max {
		return nil, errors.New("工作区文件类型、所有者、大小或权限异常")
	}
	b, err := io.ReadAll(io.LimitReader(file, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("工作区文件过大")
	}
	return b, err
}
