package desktop

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// Codex writes to a new, private per-invocation directory. Accept only the
// expected regular file and bound the read even if it grows after Stat.
func subscriptionOutput(path string) ([]byte, error) {
	const limit = 8 << 20
	invalid := errors.New("本机 Codex 返回文件无效。")
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > limit {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return nil, invalid
	}
	var attrs windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &attrs) != nil || attrs.NumberOfLinks != 1 || attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, invalid
	}
	return data, nil
}
