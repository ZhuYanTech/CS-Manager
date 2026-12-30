package workspaceassets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
)

func unpackWeb(data []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	// The first gzip member is followed by unrelated Bun data.
	gz.Multistream(false)
	archive := tar.NewReader(gz)
	web := make(map[string][]byte)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			// tar can finish before gzip has validated the checksum and trailer.
			if _, err := io.Copy(io.Discard, gz); err != nil {
				return nil, err
			}
			return web, nil
		}
		if err != nil {
			return nil, err
		}
		name, ok := strings.CutPrefix(header.Name, "./web-dist/")
		if !ok || header.Typeflag != tar.TypeReg {
			continue
		}
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
			return nil, fmt.Errorf("Web 归档路径无效 %q", name)
		}
		if _, ok := web[name]; ok {
			return nil, fmt.Errorf("Web 归档路径重复 %q", name)
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			return nil, err
		}
		web[name] = content
	}
}

func mutable(name string) bool {
	// Science verifies vendor scripts against pinned SHA-384 values before
	// loading them. Even the self-references in their comments must survive.
	if strings.HasPrefix(name, "vendor/") {
		return false
	}
	switch path.Ext(name) {
	case ".js", ".mjs", ".html", ".css", ".json", ".webmanifest":
		return true
	}
	return false
}

// relabel takes ownership of web. Keep precompressed files only if their
// original is absent or immutable, then hash sorted paths and contents together.
func relabel(web map[string][]byte) (map[string][]byte, error) {
	for name := range web {
		ext := path.Ext(name)
		if ext == ".gz" || ext == ".br" {
			base := strings.TrimSuffix(name, ext)
			if _, ok := web[base]; ok && mutable(base) {
				delete(web, name)
			}
		}
	}
	names := slices.Sorted(maps.Keys(web))
	hash := sha256.New()
	for _, name := range names {
		hash.Write([]byte(name))
		hash.Write(web[name])
	}
	suffix := fmt.Sprintf("-cs-local-%x.js", hash.Sum(nil)[:6])
	basenames := make(map[string]bool)
	var pairs []string
	for _, name := range names {
		if strings.HasSuffix(name, ".js") {
			base := path.Base(name)
			if basenames[base] {
				return nil, fmt.Errorf("Web 脚本文件名重复 %q", base)
			}
			basenames[base] = true
			if mutable(name) {
				pairs = append(pairs, base, strings.TrimSuffix(base, ".js")+suffix)
			}
		}
	}
	replace := strings.NewReplacer(pairs...)
	output := make(map[string][]byte, len(web))
	for name, content := range web {
		if mutable(name) {
			content = []byte(replace.Replace(string(content)))
			if strings.HasSuffix(name, ".js") {
				name = strings.TrimSuffix(name, ".js") + suffix
			}
		}
		output[name] = content
	}
	return output, nil
}
