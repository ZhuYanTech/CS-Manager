package workspaceassets

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestRejectUnknownLinuxCLI(t *testing.T) {
	for _, input := range [][]byte{nil, []byte("\x7fELF"), make([]byte, linuxWebStart+1)} {
		if binary, web, err := BuildLinux(input); err == nil || binary != nil || web != nil {
			t.Fatal("accepted an unverified Linux CLI")
		}
	}
}

// Read the official file only and run Node syntax checks on the transformed
// bytes. This works on all build hosts and does not start a Science process.
func TestPinnedLinux(t *testing.T) {
	path := os.Getenv("CS_TEST_PINNED_LINUX")
	if path == "" {
		t.Skip("set CS_TEST_PINNED_LINUX to the official 0.1.76 Linux x64 executable")
	}
	org, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(org) <= linuxWebStart {
		t.Fatal("truncated Linux CLI")
	}
	before, after := sha256.Sum256(org[:linuxJSStart]), sha256.Sum256(org[linuxJSEnd:])
	binary, web, err := BuildLinux(org)
	if err != nil {
		t.Fatal(err)
	}
	if len(binary) != len(org) || before != sha256.Sum256(binary[:linuxJSStart]) || after != sha256.Sum256(binary[linuxJSEnd:]) {
		t.Fatal("changed bytes outside the fixed Linux entry slot")
	}
	entry := binary[linuxJSStart:linuxJSEnd]
	for _, marker := range []string{
		`csRelease.validateServe(U,j,v,A);`,
		`csRelease.fileKeysOnly(e)?null:Lpl(`,
		`return g(y);csRelease.requireFreshKeys(e);if(t){`,
		`.client(zYn,$e);`,
		`.models($e(),t,$r);`,
		`.selection($e(),t,$r);`,
		`.withFrameModel(e.model,$e(),()=>this._executeRequestInner(e))`,
		`Directory is not under $HOME or a granted root.`,
		`if(p==="stop")`, `if(p==="url")`,
	} {
		if bytes.Count(entry, []byte(marker)) != 1 {
			t.Fatalf("expected one %q", marker)
		}
	}
	checkNormalizedEntry(t, entry, "bnc", "Gt", "c5ac23d27788d7c4cb1fbdb677ef3e0ee319aceac100cc58e8f356111e7c230c")
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(web)) {
		h.Write([]byte(name))
		h.Write(web[name])
		if strings.HasPrefix(name, "assets/index-hy9frvzd-cs-local-") {
			if !bytes.Contains(web[name], []byte("local_api")) ||
				!bytes.Contains(web[name], []byte("function Jtn({onClose:e})")) ||
				bytes.Contains(web[name], []byte("preferences/choose-folder")) {
				t.Fatal("expected the model selector and native browser folder form")
			}
		}
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != "021e8e496815edbc3410f837f58f0b663e2543afc82755abc10e55dd9cd60c00" {
		t.Fatalf("unexpected Linux web assets SHA-256: %s", got)
	}
	t.Logf("%d Linux web assets, %d bytes of Bun padding", len(web), len(entry)-len(bytes.TrimRight(entry, " ")))
	checkScripts(t, entry, web)
}
