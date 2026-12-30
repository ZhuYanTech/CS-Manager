package linuxworkspace

import (
	"strings"
	"testing"
)

func TestValidateDesktopLink(t *testing.T) {
	nonce := "/?nonce=" + strings.Repeat("1", 64)
	for _, prefix := range []string{"http://localhost:1", "http://[::1]:65535", "http://127.0.0.1:8162"} {
		if !ValidLink(prefix + nonce) {
			t.Fatal(prefix)
		}
	}
	for _, prefix := range []string{"file:///tmp/x", "https://localhost:80", "http://localhost:0", "http://localhost:00001", "http://localhost:65536", "http://localhost:1/abc", "http://localhost@elsewhere:8080", "http://localhost.evil:8", "http://127.0.0.2:8181", " http://localhost:1", "http://localhost:8" + nonce + "#"} {
		if ValidLink(prefix + nonce) {
			t.Fatal("untrusted URL")
		}
	}
}
