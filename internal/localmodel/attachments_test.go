package localmodel

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func pngData(t *testing.T, width int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, 1))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func inlineBlock(kind, media, data string) string {
	return fmt.Sprintf(`{"type":%q,"source":{"type":"base64","media_type":%q,"data":%q}}`, kind, media, data)
}

func workspaceFixture(t *testing.T, messages string) workspaceInput {
	t.Helper()
	var in workspaceInput
	if err := json.Unmarshal([]byte(`{"model":"demo","messages":[`+messages+`]}`), &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func checkAPIInput(t *testing.T, in workspaceInput, protocol, expected string) {
	t.Helper()
	raw, err := in.convert(protocol)
	if err != nil {
		t.Fatal(err)
	}
	field := "messages"
	if protocol == Responses {
		field = "input"
	}
	var data map[string]any
	var want any
	if json.Unmarshal(raw, &data) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(data[field], want) {
		t.Fatalf("unexpected %s input: %s", protocol, raw)
	}
}

func TestWorkspaceImageProtocols(t *testing.T) {
	var blocks, urls []any
	for i := 1; i <= 4; i++ {
		data := pngData(t, i)
		blocks = append(blocks, inlineBlock("image", "image/png", data))
		urls = append(urls, "data:image/png;base64,"+data)
	}
	// Science sends previews after tool results and can also nest them in
	// a result. Parallel calls must be closed before the next user message.
	in := workspaceFixture(t, fmt.Sprintf(`
		{"role":"user","content":[%s]},
		{"role":"assistant","content":[
			{"type":"tool_use","id":"a","name":"plot","input":{}},
			{"type":"tool_use","id":"b","name":"plot","input":{}}]},
		{"role":"user","content":[
			{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"first"},%s]},
			{"type":"tool_result","tool_use_id":"b","is_error":true,"content":[%s,{"type":"text","text":"second"}]},
			{"type":"text","text":"preview"},%s,{"type":"text","text":"compare"}]}`, blocks...))
	checkAPIInput(t, in, OpenAI, fmt.Sprintf(`[
		{"role":"user","content":[{"type":"image_url","image_url":{"url":%q,"detail":"auto"}}]},
		{"role":"assistant","content":"","tool_calls":[
			{"type":"function","id":"a","function":{"name":"plot","arguments":"{}"}},
			{"type":"function","id":"b","function":{"name":"plot","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"a","content":"first\n[Attachment 1 from tool result \"a\"]"},
		{"role":"tool","tool_call_id":"b","content":"[Tool error]\n[Attachment 1 from tool result \"b\"]\nsecond"},
		{"role":"user","content":[
			{"type":"text","text":"[Attachment 1 from tool result \"a\"]"},
			{"type":"image_url","image_url":{"url":%q,"detail":"auto"}},
			{"type":"text","text":"[Attachment 1 from tool result \"b\"]"},
			{"type":"image_url","image_url":{"url":%q,"detail":"auto"}},
			{"type":"text","text":"preview"},
			{"type":"image_url","image_url":{"url":%q,"detail":"auto"}},
			{"type":"text","text":"compare"}]}]`, urls...))
	checkAPIInput(t, in, Responses, fmt.Sprintf(`[
		{"role":"user","content":[{"type":"input_image","image_url":%q,"detail":"auto"}]},
		{"type":"function_call","call_id":"a","name":"plot","arguments":"{}"},
		{"type":"function_call","call_id":"b","name":"plot","arguments":"{}"},
		{"type":"function_call_output","call_id":"a","output":[
			{"type":"input_text","text":"first"},{"type":"input_image","image_url":%q,"detail":"auto"}]},
		{"type":"function_call_output","call_id":"b","output":[
			{"type":"input_text","text":"[Tool error]"},{"type":"input_image","image_url":%q,"detail":"auto"},
			{"type":"input_text","text":"second"}]},
		{"role":"user","content":[
			{"type":"input_text","text":"preview"},{"type":"input_image","image_url":%q,"detail":"auto"},
			{"type":"input_text","text":"compare"}]}]`, urls...))
}

func TestWorkspaceDocuments(t *testing.T) {
	text := `{"type":"document","source":{"type":"text","media_type":"text/plain","data":"one"}},` +
		inlineBlock("document", "text/plain", base64.StdEncoding.EncodeToString([]byte("two")))
	history, err := workspaceFixture(t, `{"role":"user","content":[`+text+`]}`).textHistory()
	if err != nil || len(history) != 1 || history[0].Content != "one\ntwo" {
		t.Fatal("missing text document", err)
	}
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7\nfixture"))
	in := workspaceFixture(t, `{"role":"user","content":[`+text+","+inlineBlock("document", "application/pdf", pdf)+`]}`)
	if _, err := in.textHistory(); err != errChatPDF {
		t.Fatal("subscription must not drop PDFs", err)
	}
	url := "data:application/pdf;base64," + pdf
	checkAPIInput(t, in, OpenAI, fmt.Sprintf(`[{"role":"user","content":[{"type":"text","text":"one"},{"type":"text","text":"two"},{"type":"file","file":{"filename":"document.pdf","file_data":%q}}]}]`, url))
	checkAPIInput(t, in, Responses, fmt.Sprintf(`[{"role":"user","content":[{"type":"input_text","text":"one"},{"type":"input_text","text":"two"},{"type":"input_file","filename":"document.pdf","file_data":%q}]}]`, url))
}

func TestWorkspaceInvalidAttachments(t *testing.T) {
	good := inlineBlock("image", "image/png", pngData(t, 1))
	for name, tt := range map[string]struct{ block, message string }{
		"url":            {`{"type":"image","source":{"type":"url","url":"file:///private-secret"}}`, "内嵌图片"},
		"id":             {`{"type":"image","source":{"type":"file","file_id":"private-secret"}}`, "内嵌图片"},
		"invalid base64": {inlineBlock("image", "image/png", "private-secret"), "格式"},
		"wrong type":     {inlineBlock("image", "image/jpeg", pngData(t, 1)), "格式"},
		"fake pdf":       {inlineBlock("document", "application/pdf", pngData(t, 1)), "文档"},
		"unsupported":    {`{"type":"audio"}`, "消息内容"},
		"too many":       {strings.Repeat(good+",", maxAttachments) + good, "分批"},
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"model":"demo","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":[` + tt.block + `]}]}]}`
			for _, protocol := range []string{"subscription", OpenAI, Responses} {
				callback := func(context.Context, string, []Message, []byte) (string, error) {
					t.Fatal("started inference")
					return "", nil
				}
				if protocol != "subscription" {
					callback = nil
				}
				w := httptest.NewRecorder()
				r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
				APIKey{Value: "private-secret"}.ServeMessages(w, r, "http://127.0.0.1:1/v1", protocol, []string{"demo"}, callback)
				reply := w.Body.String()
				if w.Code != 400 || !strings.Contains(reply, tt.message) || strings.Contains(reply, "private-secret") || strings.Contains(reply, "Anthropic Messages") {
					t.Fatalf("%s HTTP %d: %s", protocol, w.Code, reply)
				}
			}
		})
	}
}

func TestWorkspaceImageBudget(t *testing.T) {
	var budget attachmentBudget
	_, err := budget.part(wsBlock{Type: "image", Source: &blockSource{Type: "base64", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(make([]byte, maxImageBytes+1))}})
	if err != errImageSize {
		t.Fatal("wrong image size diagnostic", err)
	}
	// Image bytes must not count toward the subscription transcript limit,
	// or the token estimate used by the client to decide when to compact.
	var img bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&img, image.NewGray(image.Rect(0, 0, 1024, 1024))); err != nil {
		t.Fatal(err)
	}
	block := inlineBlock("image", "image/png", base64.StdEncoding.EncodeToString(img.Bytes()))
	body := `{"model":"demo","messages":[{"role":"user","content":[` + block + `,{"type":"tool_result","tool_use_id":"a","content":[` + block + `]}]}]}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(body))
	APIKey{}.ServeMessages(w, r, "", "", []string{"demo"}, func(context.Context, string, []Message, []byte) (string, error) {
		t.Fatal("counting started inference")
		return "", nil
	})
	var count struct {
		Input int `json:"input_tokens"`
	}
	if json.Unmarshal(w.Body.Bytes(), &count) != nil || count.Input < 4096 || count.Input > 5000 {
		t.Fatalf("incorrect image count estimate: %s", w.Body.String())
	}
	in := workspaceFixture(t, `{"role":"user","content":[`+block+`]}`)
	h, err := in.textHistory()
	if err != nil || len(h) != 1 || len(h[0].Images) != 1 || img.Len() <= maxBody || !bytes.Equal(h[0].Images[0].Data, img.Bytes()) {
		t.Fatal("image larger than the transcript limit did not survive", err)
	}
}

// Use a loopback fixture for the actual POST. The server echoes synthetic
// sensitive values in errors so we can check that none reach the workspace.
func TestWorkspaceImageTransport(t *testing.T) {
	image := pngData(t, 2)
	body := `{"model":"demo","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"plot","content":"done"},{"type":"text","text":"figure"},` + inlineBlock("image", "image/png", image) + `]}]}`
	for _, tc := range []struct {
		protocol, path, marker, reply string
		status                        int
	}{
		{Anthropic, "/v1/messages", `"media_type":"image/png"`, `{"type":"message","content":[{"type":"text","text":"seen"}]}`, 200},
		{OpenAI, "/v1/chat/completions", `"type":"image_url"`, `{"choices":[{"message":{"content":"seen"}}]}`, 200},
		{Responses, "/v1/responses", `"type":"input_image"`, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"seen"}]}]}`, 200},
		{OpenAI, "/v1/chat/completions", `"type":"image_url"`, "含图片", 400},
		{Responses, "/v1/responses", `"type":"input_image"`, "大小限制", 413},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.protocol, tc.status), func(t *testing.T) {
			const secret = "fixture-credential"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil || r.URL.Path != tc.path || r.Method != "POST" || !bytes.Contains(raw, []byte(tc.marker)) || bytes.Count(raw, []byte(image)) != 1 || bytes.Contains(raw, []byte(secret)) {
					t.Error("incorrect provider input")
				}
				w.WriteHeader(tc.status)
				if tc.status == 200 {
					io.WriteString(w, tc.reply)
				} else {
					io.WriteString(w, secret+image)
				}
			}))
			defer server.Close()
			r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
			w := httptest.NewRecorder()
			APIKey{Value: secret}.ServeMessages(w, r, server.URL, tc.protocol, []string{"demo"}, nil)
			want := tc.reply
			if tc.status == 200 {
				want = "seen"
			}
			reply := w.Body.String()
			if w.Code != tc.status || !strings.Contains(reply, want) || strings.Contains(reply, secret) || strings.Contains(reply, image) {
				t.Errorf("incorrect or unsanitized image response, status %d", w.Code)
			}
		})
	}
}
