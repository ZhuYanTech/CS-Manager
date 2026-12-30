package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

const (
	runtimePackage        = "@zhuyan-tech/cs-runtime"
	runtimeRegistry       = "https://registry.npmjs.org/" + runtimePackage + "/-/cs-runtime-"
	runtimePartSize       = 48 << 20
	linuxArchiveSize      = 170195120
	officialArchiveName   = "Claude-Science-Desktop-darwin-arm64.zip"
	officialArchiveSize   = 207663498
	officialArchiveSHA256 = "c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb"
)

type runtimeSpec struct {
	target, digest string
	size, partSize int64
	// Exclusive end of each npm volume's contiguous range of parts.
	ends []int
}

func runtimeFor(file string) (runtimeSpec, error) {
	switch file {
	case officialArchiveName:
		return runtimeSpec{"darwin-arm64", officialArchiveSHA256, officialArchiveSize, runtimePartSize, []int{2, 5}}, nil
	case "operon-linux-x64":
		return runtimeSpec{"linux-x64", workspaceassets.LinuxCLIHash, linuxArchiveSize, runtimePartSize, []int{4}}, nil
	default:
		return runtimeSpec{}, errors.New("未知安装包")
	}
}

func (s runtimeSpec) length(i int) int64 {
	return min(s.partSize, s.size-int64(i)*s.partSize)
}

// Each supported host needs only its own original payload. WSL uses Linux x64.
// The expected hash lives in the binary, independent of the downloaded data.
func bundledArchive(ctx context.Context, file string, report func(int, string)) (string, func(), error) {
	noop := func() {}
	assets := os.Getenv("CS_MANAGER_ASSETS")
	if !filepath.IsAbs(assets) {
		return "", noop, nil
	}
	s, err := runtimeFor(file)
	if err != nil {
		return "", noop, err
	}
	root := filepath.Join(assets, "runtime")
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return "", noop, nil
	}
	dir := filepath.Join(root, s.target)
	count := (s.size + s.partSize - 1) / s.partSize
	contents, err := os.ReadDir(dir)
	invalid := errors.New("本地安装包分片缺失或校验失败，请检查离线文件")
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
			n := s.length(i)
			info, e := entry.Info()
			if e != nil || entry.Name() != fmt.Sprintf("%02d.part", i) || !info.Mode().IsRegular() || info.Size() != n {
				return invalid
			}
			if report != nil {
				report(12+7*i/len(contents), "正在读取本地安装包分片")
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
		if fmt.Sprintf("%x", h.Sum(nil)) != s.digest {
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

// npm is a static mirror only. Never resolve dist-tags, run npm, forward a
// user's registry credentials or follow a redirect to a different location.
var errRuntimeUnavailable = errors.New("npm 暂时无法提供安装包")
var errRuntimeInvalid = errors.New("npm 上的 Claude Science 安装包校验失败，已停止安装")

func npmArchive(ctx context.Context, name string, report installReport) (io.ReadCloser, error) {
	s, err := runtimeFor(name)
	if err != nil {
		return nil, err
	}
	return s.fetch(ctx, runtimeRegistry, report)
}

// Keep incomplete bytes private until every part and the complete original
// match. A failed second volume can then fall back without mixing any sources.
type temporaryRuntime struct{ *os.File }

func (f temporaryRuntime) Close() error {
	return errors.Join(f.File.Close(), os.Remove(f.Name()))
}

// A nil reader and nil error means the fixed official origin may be tried.
// Malformed or unauthenticated content must never trigger that fallback.
func (s runtimeSpec) fetch(ctx context.Context, registry string, report installReport) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", "cs-manager-runtime-*")
	if err != nil {
		return nil, err
	}
	tmp := temporaryRuntime{f}
	keep := false
	defer func() {
		if !keep {
			_ = tmp.Close()
		}
	}()
	writer := &installWriter{ctx: ctx, total: s.size, report: func(percent int, _ string) {
		report.send(20+(percent-20)*55/60, "正在从 npm 获取 Claude Science "+scienceVersion)
	}}
	begin := 0
	for index, end := range s.ends {
		v := fmt.Sprintf("%s-%s.%d", scienceVersion, s.target, index+1)
		err := s.fetchVolume(ctx, registry+v+".tgz", v, begin, end, f, writer)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			var network net.Error
			if errors.Is(err, errRuntimeUnavailable) || errors.As(err, &network) {
				report.send(20, "npm 暂不可用，正在从官方获取安装包")
				return nil, nil
			}
			return nil, err
		}
		begin = end
	}
	report.send(76, "正在校验官方安装包")
	h := sha256.New()
	n, err := io.Copy(h, io.NewSectionReader(f, 0, s.size+1))
	if err != nil {
		return nil, err
	}
	if n != s.size || fmt.Sprintf("%x", h.Sum(nil)) != s.digest {
		return nil, errRuntimeInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keep = true
	return tmp, nil
}

func (s runtimeSpec) fetchVolume(ctx context.Context, url, version string, begin, end int, f *os.File, writer *installWriter) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errRuntimeUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return errRuntimeUnavailable
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" && res.Header.Get("Content-Encoding") != "identity" {
		return errRuntimeInvalid
	}

	// Bound the wire stream and the uncompressed tar separately. Metadata and
	// tar/gzip headers have at most 1 MiB of overhead for each static version.
	limit := int64(1 << 20)
	parts := make(map[string]int)
	for i := begin; i < end; i++ {
		parts[fmt.Sprintf("package/%02d.part", i)] = i
		limit += s.length(i)
	}
	if res.ContentLength > limit {
		return errRuntimeInvalid
	}
	wire := &io.LimitedReader{R: res.Body, N: limit + 1}
	z, err := gzip.NewReader(wire)
	if err != nil {
		return fmt.Errorf("%w：%w", errRuntimeInvalid, err)
	}
	defer z.Close()
	unpacked := &io.LimitedReader{R: z, N: limit + 1}
	tr := tar.NewReader(unpacked)
	seen := make(map[string]bool)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%w：%w", errRuntimeInvalid, err)
		}
		if h.Typeflag != tar.TypeReg || seen[h.Name] {
			return errRuntimeInvalid
		}
		seen[h.Name] = true
		switch h.Name {
		case "package/package.json", "package/README.md":
			if h.Size > 64<<10 {
				return errRuntimeInvalid
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return fmt.Errorf("%w：%w", errRuntimeInvalid, err)
			}
			if h.Name == "package/package.json" {
				var pkg struct{ Name, Version string }
				if json.Unmarshal(data, &pkg) != nil || pkg.Name != runtimePackage || pkg.Version != version {
					return errRuntimeInvalid
				}
			}
		default:
			i, ok := parts[h.Name]
			if !ok || h.Size != s.length(i) {
				return errRuntimeInvalid
			}
			// Never create paths from tar members. Offset writes preserve order
			// even if the package builder changes the order of its entries.
			writer.dest = io.NewOffsetWriter(f, int64(i)*s.partSize)
			if n, err := io.Copy(writer, tr); err != nil {
				return fmt.Errorf("读取 npm 安装包失败：%w", err)
			} else if n != h.Size {
				return errRuntimeInvalid
			}
		}
	}
	// Consume the gzip footer to validate its checksum and reject trailing data.
	if n, err := io.Copy(io.Discard, unpacked); err != nil || n != 0 || unpacked.N <= 0 || wire.N <= 0 || len(seen) != len(parts)+2 {
		return errRuntimeInvalid
	}
	return nil
}
