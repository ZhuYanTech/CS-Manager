// Package linuxrelease reads the publisher's immutable CS Linux artifacts.
package linuxrelease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const bucket = "https://storage.googleapis.com/operon-dist-cf94a20e-f71c-413c-bd00-9e12b1fedf59/operon-releases/"

var buildID = regexp.MustCompile(`^[0-9a-f]{8}$`)
var number = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){2}$`)
var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Release struct{ Version, Build, Hash string }
type source struct {
	base   string
	client *http.Client
}

var official = source{bucket, &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}

func (s source) get(ctx context.Context, path string) (io.ReadCloser, error) {
	q, e := http.NewRequestWithContext(ctx, "GET", s.base+path, nil)
	if e != nil {
		return nil, e
	}
	r, e := s.client.Do(q)
	if e != nil {
		return nil, e
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("官方 Linux 发布源返回 HTTP %d", r.StatusCode)
	}
	return r.Body, nil
}
func (s source) read(ctx context.Context, path string, limit int64) ([]byte, error) {
	r, e := s.get(ctx, path)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("发布清单过大")
	}
	return b, e
}
func (s source) latest(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, e := s.read(ctx, "latest", 128)
	if e != nil {
		return Release{}, e
	}
	id := strings.TrimSpace(string(b))
	if !buildID.MatchString(id) {
		return Release{}, errors.New("发布编号无效")
	}
	b, e = s.read(ctx, id+"/manifest.json", 1<<20)
	if e != nil {
		return Release{}, e
	}
	var m struct {
		Version, Sha8 string
		Sha256        map[string]string
	}
	if json.Unmarshal(b, &m) != nil || m.Sha8 != id || !number.MatchString(m.Version) || !digest.MatchString(m.Sha256["linux-x64"]) {
		return Release{}, errors.New("无法确认 Linux x64 版本和校验值")
	}
	return Release{m.Version, id, m.Sha256["linux-x64"]}, nil
}
func Latest(ctx context.Context) (Release, error) { return official.latest(ctx) }

// Fetch leaves an incomplete or corrupted file unexecutable; the caller owns its cleanup.
func Fetch(ctx context.Context, r Release, f *os.File) error { return official.fetch(ctx, r, f) }
func (s source) fetch(ctx context.Context, r Release, f *os.File) error {
	if !buildID.MatchString(r.Build) || !digest.MatchString(r.Hash) {
		return errors.New("无效发布记录")
	}
	in, e := s.get(ctx, r.Build+"/operon-linux-x64")
	if e != nil {
		return e
	}
	defer in.Close()
	h := sha256.New()
	const limit = 1 << 30
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(in, limit+1))
	if e != nil {
		return e
	}
	if n == 0 || n > limit || hex.EncodeToString(h.Sum(nil)) != r.Hash {
		return errors.New("官方 CS 下载不完整或 SHA-256 不匹配")
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return f.Chmod(0700)
}

// OpenArchive never resolves the moving "latest" pointer. Its caller verifies
// length and checksum before making the staged file executable.
func OpenArchive(ctx context.Context, build string) (io.ReadCloser, error) {
	if !buildID.MatchString(build) {
		return nil, errors.New("无效发布记录")
	}
	return official.get(ctx, build+"/operon-linux-x64")
}
