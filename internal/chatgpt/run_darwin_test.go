package chatgpt

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

func TestInstalledCatalog(t *testing.T) {
	if os.Getenv("CS_TEST_CHATGPT_CATALOG") != "1" {
		t.Skip("requires a local ChatGPT login")
	}
	c, err := Discover(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Models) == 0 || c.Plan == "" {
		t.Fatal("missing models or plan")
	}
	t.Logf("%d models, %d rate windows", len(c.Models), len(c.Limits))
	for _, m := range c.Models {
		if m.Default {
			t.Logf("default %s, efforts %v (%s)", m.ID, m.Efforts, m.DefaultEffort)
		}
	}
}

func TestServeQueriesOnlyCatalogInIsolatedEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "/private-state")
	t.Setenv("OPENAI_API_KEY", "do-not-forward")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid")
	path := home + "/fake"
	if err := os.WriteFile(path, []byte(`#!/bin/sh
[ -z "$OPENAI_API_KEY$CODEX_HOME$OPENAI_BASE_URL" ] || exit 1
[ "$1" = app-server ] && [ "$2" = --stdio ] || exit 1
[ "$3" = --forced-login-method ] && [ "$4" = chatgpt ] || exit 1
[ "$5" = --log-dir ] && [ "$6" = "$TMPDIR" ] || exit 1
[ "$7" = -c ] && [ "$8" = 'model_provider="openai"' ] || exit 1
[ "$TMPDIR" -ef . ] || exit 1
/bin/cat <<'EOF'
{"id":1,"result":{"userAgent":"codex-test"}}
{"id":2,"result":{"account":{"type":"chatgpt","planType":"plus"}}}
{"id":3,"result":{"data":[{"id":"test-a"}],"nextCursor":"p2"}}
{"id":4,"result":{"data":[{"id":"test-b"}]}}
{"id":5,"result":{"rateLimits":null}}
EOF
/bin/cat > "$HOME/wire"
`), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	catalog, err := serve(ctx, path)
	if err != nil || catalog.Plan != "plus" || len(catalog.Models) != 2 {
		t.Fatalf("expected a complete catalog, got %+v, %v", catalog, err)
	}
	b, err := os.ReadFile(home + "/wire")
	if err != nil {
		t.Fatal(err)
	}
	params := requests(t, bytes.NewBuffer(b), "initialize", "initialized", "account/read", "model/list", "model/list", "account/rateLimits/read")
	if params[2]["refreshToken"] != false || params[4]["cursor"] != "p2" {
		t.Fatal("unexpected discovery parameters")
	}
}

func TestStopHungServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENAI_API_KEY", "do-not-forward")
	t.Setenv("CODEX_HOME", "/not-the-default")
	path := t.TempDir() + "/fake"
	if err := os.WriteFile(path, []byte(`#!/bin/sh
[ -z "$OPENAI_API_KEY$CODEX_HOME" ] || exit 1
/bin/sleep 5 &
wait
`), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	before := time.Now()
	_, err := serve(ctx, path)
	if err == nil || ctx.Err() == nil || time.Since(before) > 4*time.Second {
		t.Fatalf("server did not time out: %v %v", err, ctx.Err())
	}
}
