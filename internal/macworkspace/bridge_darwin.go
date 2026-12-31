package macworkspace

import (
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// This origin is only an SDK URL placeholder. Both the catalog and model
// calls for a managed provider must use the private socket, even after exit.
const ManagedOrigin = "http://127.0.0.1:1"

func ModelSocket(home, provider string) string {
	return filepath.Join(home, ".model-"+provider[:16])
}

func Listen(home, provider string, handler http.Handler) (*http.Server, error) {
	if !sha256Pattern.MatchString(provider) || checkPrivateDir(home) != nil {
		return nil, errors.New("模型接口目录无效")
	}
	socket := ModelSocket(home, provider)
	// An unclean shutdown may leave an unbound socket, never replace a live
	// listener, file or symlink.
	if info, err := os.Lstat(socket); err == nil {
		if info.Mode()&os.ModeSocket == 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return nil, errors.New("模型服务路径已占用")
		}
		conn, err := net.DialTimeout("unix", socket, time.Second)
		if err == nil {
			conn.Close()
			return nil, errors.New("本机模型服务已在运行")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, errors.New("无法确认模型服务状态")
		}
		if err = os.Remove(socket); err != nil {
			return nil, err
		}
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, errors.New("无法打开私有模型接口")
	}
	if err = os.Chmod(socket, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10}
	go s.Serve(listener)
	return s, nil
}
