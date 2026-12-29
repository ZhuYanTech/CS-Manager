package localmodel

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

// Only exercise local serialization, model validation and counting. No
// provider or subscription is invoked by these tests.
func TestWorkspaceEnvelope(t *testing.T) {
	const data = `{
		"model":"sample","max_tokens":90,"system":[{"type":"text","text":"system"}],
		"tools":[{"name":"read","input_schema":{"type":"object"}}],"tool_choice":{"type":"auto"},
		"messages":[
			{"role":"user","content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]},
			{"role":"assistant","content":[{"type":"tool_use","name":"read","id":"id1","input":{"ref":"file"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"id1","content":[{"type":"text","text":"result"}]}]}]}`
	var in workspaceInput
	if err := json.Unmarshal([]byte(data), &in); err != nil {
		t.Fatal(err)
	}
	for protocol, fields := range map[string][]string{
		OpenAI:    {`"tool_calls"`, `"tool_call_id":"id1"`, `"role":"system"`, `"max_completion_tokens":90`},
		Responses: {`"function_call"`, `"function_call_output"`, `"call_id":"id1"`, `"max_output_tokens":90`, `"store":false`},
	} {
		raw, err := in.convert(protocol)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("%s: %v", protocol, err)
		}
		for _, field := range append(fields, "one", "two", "system", "result", "read", "parameters", "file") {
			if !strings.Contains(string(raw), field) {
				t.Errorf("missing %s in %s", field, raw)
			}
		}
	}
	history, err := in.textHistory()
	if err != nil || len(history) != 3 || !strings.Contains(history[0].Content, "system") || !strings.Contains(history[0].Content, "one\ntwo") || !strings.Contains(history[2].Content, "result") {
		t.Fatal(history, err)
	}
	for _, input := range []string{`[{"type":"image"}]`, `[{"type":"tool_result","tool_use_id":"id1","content":[{"type":"document"}]}]`} {
		in.Messages[2].Content = json.RawMessage(input)
		if _, err := in.textHistory(); err == nil {
			t.Fatal("silently dropped unsupported block")
		}
		if _, err := in.convert(Responses); err == nil {
			t.Fatal("silently dropped unsupported block")
		}
	}
}

func TestWorkspaceToolResponse(t *testing.T) {
	for protocol, raw := range map[string]string{
		OpenAI:    `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"type":"function","id":"id2","function":{"name":"read","arguments":"{\"ref\":42}"}}]}}],"usage":{"prompt_tokens":123,"completion_tokens":4}}`,
		Responses: `{"status":"completed","output":[{"type":"function_call","name":"read","call_id":"id2","arguments":"{\"ref\":42}"}],"usage":{"input_tokens":123,"output_tokens":4}}`,
	} {
		blocks, input, output, err := openAIReply(protocol, []byte(raw))
		if err != nil || len(blocks) != 1 || blocks[0]["id"] != "id2" || blocks[0]["type"] != "tool_use" || input != 123 || output != 4 {
			t.Fatal(protocol, err, blocks)
		}
		for _, stream := range []bool{false, true} {
			w := httptest.NewRecorder()
			workspaceInput{Model: "sample", Stream: stream}.reply(w, blocks, input, output)
			s := w.Body.String()
			if !strings.Contains(s, `"stop_reason":"tool_use"`) || !strings.Contains(s, `"name":"read"`) {
				t.Fatal(s)
			}
			if stream {
				if !strings.Contains(s, "input_json_delta") || !strings.HasSuffix(s, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n") {
					t.Fatal(s)
				}
			} else if !json.Valid(w.Body.Bytes()) || !strings.Contains(s, `"ref":42`) {
				t.Fatal(s)
			}
		}
		if _, _, _, err := openAIReply(protocol, []byte(strings.Replace(raw, "42}", "42", 1))); err == nil {
			t.Fatal("partial arguments must never be replayed")
		}
	}
}

func TestWorkspaceValidateAndCount(t *testing.T) {
	never := func(context.Context, string, []Message, []byte) (string, error) {
		t.Fatal("validation or counting started inference")
		return "", nil
	}
	for _, test := range []struct {
		path, body string
		code       int
	}{
		{"/v1/messages", `{"model":"unselected"}`, 400},
		{"/v1/messages", `{"model":"ok","MODEL":"unselected"}`, 400},
		{"/other", `{"model":"ok"}`, 400},
		{"/v1/messages/count_tokens", `{"model":"ok","messages":[{"role":"user","content":"text"}]}`, 200},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", test.path, strings.NewReader(test.body))
		APIKey{Value: "private-fixture"}.ServeMessages(w, r, "", "", []string{"ok"}, never)
		if w.Code != test.code || strings.Contains(w.Body.String(), "private-fixture") || (test.code == 200 && !strings.Contains(w.Body.String(), "input_tokens")) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestWorkspaceStreamCredential(t *testing.T) {
	const sample = "event: ping\ndata: {\"type\":\"ping\"}\n\nevent: message_delta\ndata: {\"text\":\"private-fixture\"}\n\n"
	r := &io.LimitedReader{R: strings.NewReader(sample), N: maxProviderBody}
	w := httptest.NewRecorder()
	APIKey{Value: "private-fixture"}.pipeEvents(w, r)
	if !w.Flushed || !strings.Contains(w.Body.String(), "ping") || strings.Contains(w.Body.String(), "private-fixture") {
		t.Fatal(w.Body.String())
	}
}

func TestWorkspaceCompletedEvent(t *testing.T) {
	const done = "event: response.completed\ndata: {\"response\":" + completedResponse + "}\n\n"
	raw, err := completedEvent(strings.NewReader(done))
	if err != nil {
		t.Fatal(err)
	}
	blocks, _, _, err := openAIReply(Responses, raw)
	if err != nil || len(blocks) != 1 || blocks[0]["text"] != "text" {
		t.Fatal(err, blocks)
	}
	for _, s := range []string{
		"event: response.failed\ndata: {\"type\":\"response.failed\"}\n\n" + done,
		"event: response.completed\ndata: {\"type\":\"response.incomplete\"}\n\n",
		"event: response.output_text.delta\ndata: {\"delta\":\"partial\"}\n\n",
	} {
		if _, err := completedEvent(strings.NewReader(s)); err == nil {
			t.Fatal("accepted unfinished response")
		}
	}
}

func TestWorkspaceEscapedCredential(t *testing.T) {
	key := APIKey{Value: "abc-123"}
	if !key.exposedJSON([]byte(`{"value":"abc\u002d123"}`)) || key.exposedJSON([]byte(`{"value":"abc\u002d456"}`)) {
		t.Fatal("escaped credential handling failed")
	}
}

func TestWorkspaceSubscriptionTools(t *testing.T) {
	const definitions = `[
		{"type":"custom","name":"read","input_schema":{"type":"object","properties":{"ref":{"type":"number"}}},"description":"read a file"},
		{"name":"list","input_schema":{"type":"object"}},
		{"type":"web_search_20250305","name":"hosted","input_schema":{"type":"object"}},
		{"name":"missing_schema"}]`
	var in workspaceInput
	if err := json.Unmarshal([]byte(`{"tools":`+definitions+`}`), &in); err != nil {
		t.Fatal(err)
	}
	tools, err := in.subscriptionTools(json.RawMessage(definitions))
	if err != nil || !tools.allowed["read"] || !tools.allowed["list"] || len(tools.allowed) != 2 || !strings.Contains(string(tools.definitions), "properties") || strings.Contains(string(tools.definitions), "hosted") {
		t.Fatal(tools, err)
	}

	const proposed = `{"text":"note","calls":[{"name":"read","arguments":"{\"ref\":12}"},{"name":"list","arguments":"{}"}]}`
	blocks, err := tools.decode(proposed)
	if err != nil || len(blocks) != 3 || blocks[0]["text"] != "note" || blocks[1]["type"] != "tool_use" || blocks[1]["id"] == blocks[2]["id"] || blocks[2]["name"] != "list" {
		t.Fatal(blocks, err)
	}
	w := httptest.NewRecorder()
	in.Stream = true
	in.reply(w, blocks, 0, 0)
	if !strings.Contains(w.Body.String(), blocks[1]["id"].(string)) || !strings.Contains(w.Body.String(), `"stop_reason":"tool_use"`) || strings.Count(w.Body.String(), "input_json_delta") != 2 {
		t.Fatal(w.Body.String())
	}
	for _, bad := range []string{
		strings.Replace(proposed, "list", "hosted", 1),
		strings.Replace(proposed, "{}", "[]", 1),
		strings.Replace(proposed, "{}", "null", 1),
		strings.Replace(proposed, "{}", "{", 1),
		proposed + "{}",
		`{"text":"x","calls":[{"name":"list","arguments":"{}","id":"supplied"}]}`,
		`{"text":"x","calls":null}`,
		`{"text":"","calls":[]}`,
	} {
		if result, err := tools.decode(bad); err == nil || len(result) > 0 {
			t.Fatal("accepted malformed or unapproved calls", bad)
		}
	}

	in.Choice.Type, in.Choice.Name = "tool", "read"
	forced, err := in.subscriptionTools(json.RawMessage(definitions))
	if err != nil || len(forced.allowed) != 1 || !forced.allowed["read"] || strings.Contains(string(forced.definitions), "list") {
		t.Fatal(forced, err)
	}
	if _, err := forced.decode(proposed); err == nil {
		t.Fatal("accepted a tool other than the selected tool")
	}
	if _, err := forced.decode(`{"text":"text","calls":[]}`); err == nil {
		t.Fatal("ignored a required tool")
	}
	in.Choice.Name = "hosted"
	if _, err := in.subscriptionTools(json.RawMessage(definitions)); err == nil {
		t.Fatal("accepted an unsupported hosted tool")
	}

	in.Choice.Type, in.Choice.Single = "any", true
	single, err := in.subscriptionTools(json.RawMessage(definitions))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := single.decode(proposed); err == nil {
		t.Fatal("accepted parallel calls while disabled")
	}
	if _, err := single.decode(`{"text":"","calls":[{"name":"list","arguments":"{}"}]}`); err != nil {
		t.Fatal(err)
	}

	in.Choice.Type = "none"
	disabled, err := in.subscriptionTools(json.RawMessage(definitions))
	if err != nil || disabled.definitions != nil {
		t.Fatal(err)
	}
	literal, err := disabled.decode(proposed)
	if err != nil || len(literal) != 1 || literal[0]["type"] != "text" || literal[0]["text"] != proposed {
		t.Fatal("interpreted text as an operation with tools disabled")
	}
}
