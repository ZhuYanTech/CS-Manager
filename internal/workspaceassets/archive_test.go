package workspaceassets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"testing"
)

func webArchive(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range []*tar.Header{
		{Name: "./web-dist/dir/", Typeflag: tar.TypeDir},
		{Name: "./web-dist/link", Typeflag: tar.TypeSymlink, Linkname: "/outside"},
		{Name: "./other.txt", Typeflag: tar.TypeReg},
	} {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		h := &tar.Header{Name: "./web-dist/" + name, Typeflag: tar.TypeReg, Size: 2}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("ok")); err != nil {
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

func TestUnpackWeb(t *testing.T) {
	raw := webArchive(t, "dir/模型.js")
	web, err := unpackWeb(append(raw, []byte("trailing Bun bytes")...))
	if err != nil || len(web) != 1 || string(web["dir/模型.js"]) != "ok" {
		t.Fatal(web, err)
	}
	for _, name := range []string{"../escape", "dir/../file", "/absolute", "dir//file", "dir/./file", `dir\file`, "."} {
		if _, err := unpackWeb(webArchive(t, name)); err == nil {
			t.Errorf("accepted unsafe path %q", name)
		}
	}
	corrupt := bytes.Clone(raw)
	corrupt[len(corrupt)-8] ^= 1
	for name, bad := range map[string][]byte{
		"duplicate": webArchive(t, "file", "file"),
		"truncated": raw[:len(raw)-1],
		"checksum":  corrupt,
		"not gzip":  []byte("not gzip"),
	} {
		if _, err := unpackWeb(bad); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestRelabel(t *testing.T) {
	web := map[string][]byte{
		"a/x.js": []byte("x.js"), "a/x.js.gz": []byte("old"), "a/x.js.br": []byte("old"),
		"b.mjs": []byte("x.js"), "b.mjs.gz": []byte("old"),
		"c.html": []byte("a/x.js"), "c.html.br": []byte("old"),
		"d.png": []byte("x.js"), "d.png.gz": []byte("zip"), "e.js.br": []byte("orphan"),
	}
	// The cache key includes sorted unmodified paths and bytes, excluding stale
	// compressed variants. Each JS basename is rewritten in text files only.
	sum := sha256.Sum256([]byte("a/x.jsx.jsb.mjsx.jsc.htmla/x.jsd.pngx.jsd.png.gzzipe.js.brorphan"))
	js := fmt.Sprintf("x-cs-local-%x.js", sum[:6])
	got, err := relabel(web)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a/" + js: js, "b.mjs": js, "c.html": "a/" + js, "d.png": "x.js", "d.png.gz": "zip", "e.js.br": "orphan"}
	if len(got) != len(want) {
		t.Fatalf("expected %d files, got %d", len(want), len(got))
	}
	for name, content := range want {
		if string(got[name]) != content {
			t.Errorf("expected %q in %s, got %q", content, name, got[name])
		}
	}
	if _, err := relabel(map[string][]byte{"a/x.js": nil, "b/x.js": nil}); err == nil {
		t.Fatal("accepted ambiguous basenames")
	}
}

func TestRelabelPreservesViewerAssets(t *testing.T) {
	const viewer = "vendor/structureHost-2.js"
	const code = "// structureHost-2.js\n/* main.js, structureHost-2.js.LICENSE.txt */"
	const ref = `"vendor/structureHost-2.js","sha384-original"`
	got, err := relabel(map[string][]byte{
		viewer:              []byte(code),
		viewer + ".br":      []byte("compressed"),
		"assets/main.js":    []byte(ref),
		"assets/main.js.br": []byte("stale"),
		"index.html":        []byte("assets/main.js"),
	})
	if err != nil {
		t.Fatal(err)
	}
	main := string(got["index.html"])
	if len(got) != 4 || main == "assets/main.js" || string(got[main]) != ref ||
		string(got[viewer]) != code || string(got[viewer+".br"]) != "compressed" {
		t.Fatal("changed pinned vendor script, its URL or compressed copy, or failed to relabel app JS")
	}
}
