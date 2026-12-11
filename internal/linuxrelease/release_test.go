package linuxrelease

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestOfficialReleaseDigest(t *testing.T) {
	const binary = "example linux binary"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(binary)))
	const id = "abcd1234"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprint(w, id)
		case "/" + id + "/manifest.json":
			fmt.Fprintf(w, `{"version":"0.1.76","sha8":"%s","sha256":{"linux-x64":"%s"}}`, id, hash)
		case "/" + id + "/operon-linux-x64":
			fmt.Fprint(w, binary)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := source{srv.URL + "/", srv.Client()}
	r, err := s.latest(context.Background())
	if err != nil || r.Hash != hash {
		t.Fatal(r, err)
	}
	for _, valid := range []bool{true, false} {
		if !valid {
			r.Hash = fmt.Sprintf("%064x", 0)
		}
		f, err := os.CreateTemp(t.TempDir(), "dl")
		if err != nil {
			t.Fatal(err)
		}
		err = s.fetch(context.Background(), r, f)
		info, statErr := f.Stat()
		f.Close()
		if statErr != nil || (err == nil) != valid {
			t.Fatal(err, statErr)
		}
		if !valid && info.Mode().Perm()&0111 != 0 && os.PathSeparator != '\\' {
			t.Fatal("bad download is executable")
		}
	}
}
