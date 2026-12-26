package workspaceassets

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// This test is read-only. No application copy or local workspace is required.
func TestPinnedOfficial(t *testing.T) {
	if os.Getenv("CS_TEST_PINNED_OFFICIAL") != "1" {
		t.Skip("requires the pinned 0.1.76 application and Node.js")
	}
	original, err := os.ReadFile("/Applications/Claude Science.app/Contents/Resources/bin/claude-science")
	if err != nil {
		t.Fatal(err)
	}
	picker, err := os.ReadFile("../../resources/workspace/folder-picker.js")
	if err != nil {
		t.Fatal(err)
	}
	size := len(original)
	if size <= webStart {
		t.Fatal("truncated source CLI")
	}
	before, after := sha256.Sum256(original[:jsStart]), sha256.Sum256(original[jsEnd:])
	binary, web, err := Build(original, picker)
	if err != nil {
		t.Fatal(err)
	}
	if len(binary) != size || sha256.Sum256(binary[:jsStart]) != before || sha256.Sum256(binary[jsEnd:]) != after {
		t.Fatal("changed bytes outside the fixed Bun entry slot")
	}
	entry := binary[jsStart:jsEnd]
	checkEntry(t, entry)
	// Golden hash of sorted published names and bytes from the 0.1.76 builder.
	hash := sha256.New()
	names := slices.Sorted(maps.Keys(web))
	for _, name := range names {
		hash.Write([]byte(name))
		hash.Write(web[name])
	}
	if got := fmt.Sprintf("%x", hash.Sum(nil)); got != "b74eba799d53a7ed905e7b2cefa1579aff30d2073f40498e2f97a03f0672c627" {
		t.Fatalf("unexpected SHA-256 for %d published web assets: %s", len(web), got)
	}
	t.Logf("%d published web assets, %d bytes of Bun padding", len(web), len(entry)-len(bytes.TrimRight(entry, " ")))
	t.Run("Node", func(t *testing.T) {
		check := func(name string, data []byte) {
			t.Helper()
			runNode(t, name, data, "--input-type=module", "--check")
		}
		check("Bun entry", entry)
		scripts := 0
		for _, name := range names {
			if strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".mjs") {
				check(name, web[name])
				scripts++
			}
		}
		t.Logf("syntax checked Bun and %d web scripts", scripts)
		sources := make(map[string]string)
		for _, script := range []string{indexScript} {
			stem := strings.TrimSuffix(script, ".js")
			for _, name := range names {
				if strings.HasPrefix(name, "assets/"+stem+"-cs-local-") && strings.HasSuffix(name, ".js") {
					if _, ok := sources[stem]; ok {
						t.Fatalf("multiple published scripts for %s", stem)
					}
					sources[stem] = string(web[name])
				}
			}
			if sources[stem] == "" {
				t.Fatalf("missing published script for %s", stem)
			}
		}
		input, err := json.Marshal(sources)
		if err != nil {
			t.Fatal(err)
		}
		runNode(t, "published web", input, "../../tests/published_web.cjs")
	})
}

func checkEntry(t *testing.T, entry []byte) {
	t.Helper()
	for _, marker := range []string{
		`function U2(e,t){if(!t)throw new hk("This build requires signing in with your Claude account. API keys are not supported.");if(process.env.CS_LOCAL_MODE==="1")csRelease.denyCustomRoute();`,
		`async function Vln(e,t){if(process.env.CS_LOCAL_MODE==="1")csRelease.denyCustomRoute();`,
		`async function _$i(e,t){if(process.env.CS_LOCAL_MODE==="1")csRelease.denyCustomRoute();`,
		`async executeRequest(e){if(process.env.CS_LOCAL_MODE==="1")csRelease.denyCustomRoute();`,
		`function dbo(e,t=csRelease.fileKeysOnly(e)?null:Yfl(`,
		`return g(y);csRelease.requireFreshKeys(e);if(t){`,
		`e.post("/api/preferences/choose-folder",{preHandler:mN},csRelease.pickFolder)`,
		`if(process.env.CS_LOCAL_MODE==="1")throw Error("Stop this workspace from CS Manager");if(!await ag(e)){if(zk())`,
	} {
		if bytes.Count(entry, []byte(marker)) != 1 {
			t.Fatalf("expected a single %q", marker)
		}
	}
	if !bytes.Contains(entry, []byte("Directory is not under $HOME or a granted root.")) {
		t.Fatal("missing native path grant check")
	}
	// Compression can vary between zlib implementations. Undo that one encoding
	// and padding, then compare all JS against the previous builder's output
	// with only the Manager-owned stop branch substituted.
	prefix, rest, ok := bytes.Cut(entry, []byte(`enc=Ft("node:zlib").inflateSync(Buffer.from("`))
	packed, suffix, end := bytes.Cut(rest, []byte(`","base64")).toString()`))
	if !ok || !end {
		t.Fatal("missing encoded helper")
	}
	r, err := zlib.NewReader(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(packed)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	hash := sha256.New()
	hash.Write(prefix)
	hash.Write([]byte("enc=`"))
	if _, err := io.Copy(hash, r); err != nil {
		t.Fatal(err)
	}
	hash.Write([]byte("`"))
	hash.Write(bytes.TrimRight(suffix, " "))
	if got := fmt.Sprintf("%x", hash.Sum(nil)); got != "ac707e7e413b9d783bac955bd52819983cfcdfe9f6f898817a960ed66d97f7cf" {
		t.Fatalf("unexpected normalized entry SHA-256: %s", got)
	}
}

func runNode(t *testing.T, name string, input []byte, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", args...)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s failed: %v\n%s", name, err, out[max(0, len(out)-1200):])
	}
	if len(out) > 0 {
		t.Logf("%s: %s", name, out)
	}
}
