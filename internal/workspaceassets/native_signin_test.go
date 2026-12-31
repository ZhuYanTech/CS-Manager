package workspaceassets

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

func TestPinnedNativeSignIn(t *testing.T) {
	if os.Getenv("CS_TEST_PINNED_OFFICIAL") != "1" {
		t.Skip("requires the pinned 0.1.76 application and Node.js")
	}
	binary, err := os.ReadFile("/Applications/Claude Science.app/Contents/Resources/bin/claude-science")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(binary)) != CLIHash {
		t.Fatal("unexpected source executable")
	}
	web, err := unpackWeb(binary[webStart:])
	if err != nil {
		t.Fatal(err)
	}
	patched, err := applyNativeSignIn(string(web["assets/"+indexScript]))
	if err != nil {
		t.Fatal(err)
	}
	runNode(t, "native sign-in", []byte(patched), "testdata/native_signin.cjs")
}
