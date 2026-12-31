//go:build darwin || linux

package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

// Run the real bridge with an offline CLI fixture. It sees only generated images,
// a synthetic tool call and the isolated working directory.
func TestSubscriptionImageHandoff(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	bin := filepath.Join(tmp, "fake codex")
	const script = `#!/bin/sh
set -eu
root=$(dirname "$0")
permissions() {
  case "$(uname -s)" in
    Darwin) stat -f '%Lp' "$1" ;;
    Linux) stat -c '%a' "$1" ;;
  esac
}
test "$PWD" -ef "$TMPDIR"
test "$(permissions .)" = 700
printf '%s' "$PWD" > "$root/workdir"
test "$1" = exec
test -z "${OPENAI_API_KEY-}${CODEX_HOME-}${OPENAI_BASE_URL-}"
for required in '--model selected' '--effort medium' '--sandbox read-only' '-c model_provider="openai"' '-c forced_login_method="chatgpt"'; do
  case " $* " in
    *" $required "*) ;;
    *) exit 2 ;;
  esac
done
count=0
while test "$#" -gt 1; do
  case "$1" in
    --output-last-message) out="$2";;
    --output-schema) test -s "$2"; test "$(permissions "$2")" = 600; schema=1;;
    --image)
      count=$((count+1))
      test "$(permissions "$2")" = 600
      cmp "$root/$count" "$2"
      ;;
  esac
  shift
done
test "$1" = -
test "$count" = 4
test "$schema" = 1
cat > "$root/stdin"
case "$(cat "$root/mode")" in
  cancel) touch "$root/ready"; exec /bin/sleep 15;;
  error) exit 7;;
esac
printf '%s' '{"text":"fixture","calls":[]}' > "$out"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "never-forward")
	t.Setenv("CODEX_HOME", "never-forward")
	t.Setenv("OPENAI_BASE_URL", "https://example.invalid")
	var images []string
	for i := 1; i <= 4; i++ {
		im := image.NewRGBA(image.Rect(0, 0, 3, 3))
		im.Set(0, 0, color.RGBA{R: uint8(i * 48), A: 255})
		var buf bytes.Buffer
		media := "image/png"
		var err error
		if i == 2 {
			media = "image/jpeg"
			err = jpeg.Encode(&buf, im, nil)
		} else {
			err = png.Encode(&buf, im)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, fmt.Sprint(i)), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		images = append(images, fmt.Sprintf(`{"type":"image","source":{"type":"base64","media_type":%q,"data":%q}}`, media, base64.StdEncoding.EncodeToString(buf.Bytes())))
	}
	request := fmt.Sprintf(`{"model":"selected","tools":[{"name":"plot","input_schema":{"type":"object"}}],"messages":[
		{"role":"user","content":[%s]},
		{"role":"assistant","content":[{"type":"tool_use","id":"call1","name":"plot","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"call1","content":[{"type":"text","text":"output A"},%s]},
		{"type":"text","text":"preview B"},%s,{"type":"text","text":"preview C"},%s]}]}`, images[0], images[1], images[2], images[3])
	for _, mode := range []string{"success", "error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(tmp, "mode"), []byte(mode), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if mode == "cancel" {
				go func() {
					tick := time.NewTicker(10 * time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-tick.C:
							if _, err := os.Stat(filepath.Join(tmp, "ready")); err == nil {
								cancel()
								return
							}
						}
					}
				}()
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(ctx, "POST", "/v1/messages", strings.NewReader(request))
			callback := func(c context.Context, model string, h []localmodel.Message, tools []byte) (string, error) {
				out, err := runSubscription(c, bin, model, "medium", h, tools)
				if mode == "cancel" && err != context.Canceled {
					t.Fatalf("cancellation: %v", err)
				}
				return out, err
			}
			localmodel.APIKey{}.ServeMessages(w, r, "", chatGPTProtocol, []string{"selected"}, callback)
			if mode == "success" {
				if w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"fixture"`) {
					t.Fatalf("bridge HTTP %d, %s", w.Code, w.Body.String())
				}
			} else if w.Code != 502 {
				t.Fatalf("unexpected status %d", w.Code)
			}
			work, err := os.ReadFile(filepath.Join(tmp, "workdir"))
			if err != nil || !filepath.IsAbs(string(work)) {
				t.Fatal("no workdir", err)
			}
			if _, err := os.Stat(string(work)); !os.IsNotExist(err) {
				t.Fatal("private image files still present")
			}
			if err := os.Remove(filepath.Join(tmp, "workdir")); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(tmp, "stdin"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(tmp, "stdin")); err != nil {
				t.Fatal(err)
			}
			_, raw, ok := strings.Cut(string(b), "Conversation follows.\n")
			var transcript []localmodel.Message
			if !ok || strings.Contains(raw, "base64") || strings.Contains(raw, "iVBOR") || strings.Contains(raw, "image-") || json.Unmarshal([]byte(raw), &transcript) != nil || len(transcript) != 3 ||
				transcript[0].Content != "[Image 1]" || transcript[2].Content != "[Tool result call1 error=false] output A\n[Image 2]\npreview B\n[Image 3]\npreview C\n[Image 4]" {
				t.Fatal("image contents, order or tool association are wrong")
			}
		})
	}
}
