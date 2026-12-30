package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type runtimeMember struct{ name, data string }

func runtimeTGZ(t *testing.T, version string, members ...runtimeMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	members = append(members, runtimeMember{"package/package.json", fmt.Sprintf(`{"name":"@zhuyan-tech/cs-runtime","version":%q}`, version)}, runtimeMember{"package/README.md", "static assets"})
	for _, m := range members {
		if err := tw.WriteHeader(&tar.Header{Name: m.name, Mode: 0600, Size: int64(len(m.data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, m.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestNPMRuntime(t *testing.T) {
	// Two npm versions, three small parts. The first volume deliberately has
	// reverse tar order. No original archive or network access is required.
	const a, b = "0.1.76-darwin-arm64.1", "0.1.76-darwin-arm64.2"
	spec := runtimeSpec{"darwin-arm64", fmt.Sprintf("%x", sha256.Sum256([]byte("abcdefg"))), 7, 3, []int{2, 3}}
	first := runtimeTGZ(t, a, runtimeMember{"package/01.part", "def"}, runtimeMember{"package/00.part", "abc"})
	last := runtimeMember{"package/02.part", "g"}
	second := runtimeTGZ(t, b, last)
	for _, tc := range []struct {
		name     string
		status   int
		second   []byte
		fallback bool
	}{
		{"complete", 200, second, false},
		{"missing version", 404, nil, true},
		{"registry offline", 503, nil, true},
		{"unexpected redirect", 302, nil, false},
		{"wrong checksum", 200, runtimeTGZ(t, b, runtimeMember{last.name, "z"}), false},
		{"missing part", 200, runtimeTGZ(t, b), false},
		{"wrong metadata", 200, runtimeTGZ(t, a, last), false},
		{"wrong size", 200, runtimeTGZ(t, b, runtimeMember{last.name, "gg"}), false},
		{"duplicate", 200, runtimeTGZ(t, b, last, last), false},
		{"unexpected path", 200, runtimeTGZ(t, b, last, runtimeMember{"package/../other", "x"}), false},
		{"wrong volume", 200, first, false},
		{"truncated gzip", 200, second[:len(second)-3], false},
		{"oversized response", 200, make([]byte, 2<<20), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(key, tmp)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
					t.Errorf("invalid registry request: %s", r.URL)
				}
				switch r.URL.Path {
				case "/cs-runtime-" + a + ".tgz":
					_, _ = w.Write(first)
				case "/cs-runtime-" + b + ".tgz":
					if tc.status == 302 {
						w.Header().Set("Location", "/redirected")
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write(tc.second)
				default:
					t.Errorf("unexpected request: %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			last := 0
			in, err := spec.fetch(t.Context(), server.URL+"/cs-runtime-", installReport(func(n int, text string) {
				if n < last || n > 80 || text == "" {
					t.Errorf("invalid progress %d %q after %d", n, text, last)
				}
				last = n
			}).advancing())
			if tc.name == "complete" {
				if err != nil || in == nil || last != 76 {
					t.Fatal(in, err, last)
				}
				data, err := io.ReadAll(in)
				if closeErr := in.Close(); err != nil || closeErr != nil || string(data) != "abcdefg" {
					t.Fatal(string(data), err, closeErr)
				}
			} else if in != nil || tc.fallback != (err == nil) {
				t.Fatal("unexpected download or fallback", in, err)
			}
			if files, err := filepath.Glob(filepath.Join(tmp, "cs-manager-runtime-*")); err != nil || len(files) != 0 {
				t.Fatal("left staging files", files, err)
			}
		})
	}
}

func TestNPMRuntimeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel(); w.WriteHeader(503) }))
	defer srv.Close()
	spec, _ := runtimeFor("operon-linux-x64")
	if in, err := spec.fetch(ctx, srv.URL+"/", nil); in != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(in, err)
	}
}

// Optional end-to-end verification of the three packed, immutable npm versions.
func TestPackedNPMRuntime(t *testing.T) {
	root := os.Getenv("CS_TEST_RUNTIME_DIR")
	if root == "" {
		t.Skip("set CS_TEST_RUNTIME_DIR to the packed runtime directory")
	}
	for _, file := range []string{officialArchiveName, "operon-linux-x64"} {
		t.Run(file, func(t *testing.T) {
			spec, err := runtimeFor(file)
			if err != nil {
				t.Fatal(err)
			}
			paths := map[string]string{}
			for i := range spec.ends {
				name := fmt.Sprintf("cs-runtime-%s-%s.%d.tgz", scienceVersion, spec.target, i+1)
				paths["/"+name] = filepath.Join(root, "zhuyan-tech-"+name)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name, ok := paths[r.URL.Path]
				if !ok {
					http.NotFound(w, r)
					return
				}
				http.ServeFile(w, r, name)
			}))
			defer srv.Close()
			in, err := spec.fetch(t.Context(), srv.URL+"/cs-runtime-", nil)
			if err != nil || in == nil {
				t.Fatal(in, err)
			}
			defer in.Close()
			h := sha256.New()
			if n, err := io.Copy(h, in); err != nil || n != spec.size || fmt.Sprintf("%x", h.Sum(nil)) != spec.digest {
				t.Fatal("installed payload differs", n, err)
			}
		})
	}
}
