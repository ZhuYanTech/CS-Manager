package localmodel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
)

type wireObject map[string]any

type workspaceInput struct {
	Model    string
	Stream   bool
	System   json.RawMessage
	Messages []struct {
		Role    string
		Content json.RawMessage
	}
	Tools []struct {
		Type, Name, Description string
		Schema                  json.RawMessage `json:"input_schema"`
	}
	Choice struct {
		Type, Name string
		Single     bool `json:"disable_parallel_tool_use"`
	} `json:"tool_choice"`
	Max         int `json:"max_tokens"`
	Temperature *float64
}

type wsBlock struct {
	Type, Text, ID, Name string
	Input, Content       json.RawMessage
	Source               *blockSource
	ToolID               string `json:"tool_use_id"`
	IsError              bool   `json:"is_error"`
}

// ServeMessages is only for requests from the local workspace session. The
// manager supplies the endpoint, permitted models and key, never the caller.
func (key APIKey) ServeMessages(w http.ResponseWriter, r *http.Request, base, protocol string, models []string, chat func(context.Context, string, []Message, []byte) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	fail := func(status int, message string) {
		kind := "api_error"
		if status == http.StatusRequestEntityTooLarge {
			kind = "request_too_large"
		} else if status == http.StatusBadRequest {
			kind = "invalid_request_error"
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(wireObject{"type": "error", "error": wireObject{"type": kind, "message": message}})
	}
	count := r.URL.Path == "/v1/messages/count_tokens"
	if r.Method != http.MethodPost || (!count && r.URL.Path != "/v1/messages") || (r.URL.RawQuery != "" && r.URL.RawQuery != "beta=true") {
		fail(http.StatusBadRequest, "请求路径无效。")
		return
	}
	// Re-encode top-level fields so a duplicate model cannot be interpreted
	// differently by the destination. Do not forward inbound auth or cookies.
	const tooBig = "请求超过 32 MiB，请减少附件或缩短对话后重试。"
	if r.ContentLength > maxWorkspaceRequest {
		fail(http.StatusRequestEntityTooLarge, tooBig)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWorkspaceRequest))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(http.StatusRequestEntityTooLarge, tooBig)
		return
	}
	var fields map[string]json.RawMessage
	var model string
	if err != nil || json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["model"], &model) != nil || !ValidWorkspaceID(model) || !slices.Contains(models, model) {
		fail(http.StatusBadRequest, "请检查请求大小、内容及本次选择的模型。")
		return
	}
	for name := range fields {
		if name != "model" && strings.EqualFold(name, "model") {
			fail(http.StatusBadRequest, "模型字段无效。")
			return
		}
	}
	native := chat == nil && protocol == Anthropic
	if chat == nil && !native && protocol != OpenAI && protocol != Responses {
		fail(http.StatusBadRequest, "模型服务协议无效。")
		return
	}
	var in workspaceInput
	if !native {
		if json.Unmarshal(data, &in) != nil || len(in.Messages) == 0 || in.Model != model {
			fail(http.StatusBadRequest, "消息格式无效。")
			return
		}
		// Estimate locally without inference. Counting base64 as text can
		// trigger premature compaction after a single plot.
		if count {
			images, encoded := in.imageStats()
			estimate := (len(data)-encoded+2)/3 + images*2048
			json.NewEncoder(w).Encode(wireObject{"input_tokens": estimate})
			return
		}
	}
	const unavailable = "模型服务未返回有效结果，请检查模型与接口配置。"
	if chat != nil {
		history, err := in.textHistory()
		if err != nil {
			fail(http.StatusBadRequest, inputMessage(err))
			return
		}
		tools, err := in.subscriptionTools(fields["tools"])
		if err != nil {
			fail(http.StatusBadRequest, errUnsupportedTool.Error())
			return
		}
		text, err := chat(r.Context(), model, history, tools.definitions)
		if err != nil && slices.ContainsFunc(history, func(m Message) bool { return len(m.Images) > 0 }) {
			fail(http.StatusBadGateway, "ChatGPT 未能处理含图片的请求，请检查所选模型是否支持图片输入，或减少图片后重试。")
			return
		}
		if err != nil || strings.TrimSpace(text) == "" || len(text) > maxProviderBody || key.exposed(text) {
			fail(http.StatusBadGateway, unavailable)
			return
		}
		blocks, err := tools.decode(text)
		if err != nil {
			fail(http.StatusBadGateway, unavailable)
			return
		}
		in.reply(w, blocks, 0, 0)
		return
	}
	prefix, err := ProviderBaseURL(base)
	if err != nil {
		fail(http.StatusBadRequest, "模型服务地址或协议无效。")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1")
	if native {
		data, err = json.Marshal(fields)
		if r.URL.RawQuery == "beta=true" {
			path += "?beta=true"
		}
	} else {
		path = "/chat/completions"
		if protocol == Responses {
			path = "/responses"
		}
		data, err = in.convert(protocol)
	}
	if err != nil {
		fail(http.StatusBadRequest, inputMessage(err))
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, prefix+path, bytes.NewReader(data))
	if err != nil || key.headers(req, protocol, provider) != nil {
		fail(http.StatusBadRequest, "请检查服务地址与密钥。")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if native || protocol == Responses {
		req.Header.Set("Accept", "text/event-stream, application/json")
	}
	if beta := r.Header.Get("Anthropic-Beta"); native && beta != "" {
		req.Header.Set("Anthropic-Beta", beta)
	}
	h := http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect, Timeout: 5 * time.Minute}
	res, err := h.Do(req)
	if err != nil {
		fail(http.StatusBadGateway, unavailable)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		status := res.StatusCode
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		message := unavailable
		if status == http.StatusRequestEntityTooLarge {
			message = "请求超过模型服务的大小限制，请减少附件或缩短对话后重试。"
		} else if !native && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) {
			if images, _ := in.imageStats(); images > 0 {
				message = "模型服务拒绝了含图片的请求，请检查接口、所选模型的图片输入能力及附件限制。"
			}
		}
		fail(status, message)
		return
	}
	body := &io.LimitedReader{R: res.Body, N: maxProviderBody + 1}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	switch {
	case media == "text/event-stream" && native && !count:
		key.pipeEvents(w, body)
		return
	case media == "text/event-stream" && protocol == Responses:
		data, err = completedEvent(body)
	default:
		data, err = io.ReadAll(body)
	}
	if err != nil || body.N == 0 || !json.Valid(data) || key.exposedJSON(data) {
		fail(http.StatusBadGateway, unavailable)
		return
	}
	if native {
		var envelope struct {
			Type  string
			Error *json.RawMessage
		}
		if json.Unmarshal(data, &envelope) != nil || envelope.Error != nil || envelope.Type == "error" {
			fail(http.StatusBadGateway, unavailable)
			return
		}
		w.Write(data)
		return
	}
	blocks, input, output, err := openAIReply(protocol, data)
	if err != nil {
		fail(http.StatusBadGateway, unavailable)
		return
	}
	in.reply(w, blocks, input, output)
}

func (key APIKey) exposed(s string) bool { return key.Value != "" && strings.Contains(s, key.Value) }

func (key APIKey) exposedJSON(data []byte) bool {
	if key.Value == "" {
		return false
	}
	if key.exposed(string(data)) {
		return true
	}
	if !bytes.Contains(data, []byte{'\\'}) {
		return false
	}
	// A raw byte comparison alone misses JSON-escaped header values.
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	for {
		token, err := d.Token()
		if err != nil {
			return err != io.EOF
		}
		if value, ok := token.(string); ok && key.exposed(value) {
			return true
		}
	}
}

// Preserve native streaming latency, but never relay arbitrary provider
// diagnostics, response headers or a credential reflected in a data line.
func (key APIKey) pipeEvents(w http.ResponseWriter, body *io.LimitedReader) {
	w.Header().Set("Content-Type", "text/event-stream")
	s := bufio.NewScanner(body)
	s.Buffer(nil, maxProviderBody)
	for s.Scan() {
		line := s.Text()
		if key.exposed(line) || strings.TrimSpace(strings.TrimPrefix(line, "event:")) == "error" || body.N == 0 {
			return
		}
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			var event struct{ Type string }
			if key.exposedJSON([]byte(data)) || (json.Unmarshal([]byte(data), &event) == nil && event.Type == "error") {
				return
			}
		}
		fmt.Fprintln(w, line)
		if line == "" {
			http.NewResponseController(w).Flush()
		}
	}
}

func contentBlocks(data json.RawMessage) ([]wsBlock, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return nil, err
		}
		return []wsBlock{{Type: "text", Text: text}}, nil
	}
	var blocks []wsBlock
	err := json.Unmarshal(data, &blocks)
	return blocks, err
}

func textBlocks(data json.RawMessage) (string, error) {
	blocks, err := contentBlocks(data)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, b := range blocks {
		if b.Type != "text" {
			return "", errUnsupported
		}
		parts = append(parts, b.Text)
	}
	return strings.Join(parts, "\n"), nil
}

type subscriptionTools struct {
	definitions      []byte
	allowed          map[string]bool
	required, single bool
}

// Forward only callable client tools. Hosted provider features have no
// corresponding local operation. Keep the full schema of each retained tool.
func (in workspaceInput) subscriptionTools(raw json.RawMessage) (subscriptionTools, error) {
	var tools subscriptionTools
	switch in.Choice.Type {
	case "none":
		return tools, nil
	case "any", "tool":
		tools.required = true
	case "", "auto":
	default:
		return tools, errUnsupported
	}
	var entries []json.RawMessage
	if len(raw) > 0 && json.Unmarshal(raw, &entries) != nil || len(entries) != len(in.Tools) {
		return tools, errUnsupported
	}
	tools.single = in.Choice.Single
	tools.allowed = make(map[string]bool)
	var allowed []json.RawMessage
	for i, t := range in.Tools {
		if t.Type != "" && t.Type != "custom" || in.Choice.Type == "tool" && in.Choice.Name != t.Name {
			continue
		}
		var schema struct{ Type string }
		if t.Name == "" || strings.TrimSpace(t.Name) != t.Name || len(t.Schema) == 0 || t.Schema[0] != '{' || json.Unmarshal(t.Schema, &schema) != nil || (schema.Type != "" && schema.Type != "object") {
			continue
		}
		if tools.allowed[t.Name] {
			return tools, errUnsupported
		}
		tools.allowed[t.Name] = true
		allowed = append(allowed, entries[i])
	}
	if len(allowed) == 0 {
		if tools.required {
			return tools, errUnsupported
		}
		return tools, nil
	}
	var err error
	tools.definitions, err = json.Marshal(allowed)
	return tools, err
}

// Structured responses only propose operations to Science. The workspace
// owns approval, execution and the subsequent tool_result for each fresh ID.
func (tools subscriptionTools) decode(raw string) ([]wireObject, error) {
	if len(tools.definitions) == 0 {
		return []wireObject{{"type": "text", "text": raw}}, nil
	}
	var result struct {
		Text  *string
		Calls []struct{ Name, Arguments string }
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&result) != nil || d.Decode(new(any)) != io.EOF || result.Text == nil || result.Calls == nil ||
		tools.required && len(result.Calls) == 0 || tools.single && len(result.Calls) > 1 {
		return nil, errResponse
	}
	var blocks []wireObject
	if strings.TrimSpace(*result.Text) != "" {
		blocks = append(blocks, wireObject{"type": "text", "text": *result.Text})
	}
	for _, call := range result.Calls {
		if !tools.allowed[call.Name] {
			return nil, errResponse
		}
		block, err := toolBlock("toolu_"+rand.Text(), call.Name, call.Arguments)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return nil, errResponse
	}
	return blocks, nil
}

func toolBlock(id, name, args string) (wireObject, error) {
	var input map[string]json.RawMessage
	if id == "" || name == "" || json.Unmarshal([]byte(args), &input) != nil || input == nil {
		return nil, errResponse
	}
	return wireObject{"type": "tool_use", "name": name, "id": id, "input": input}, nil
}

// Preserve the original order of text, tool results and image references.
func (in workspaceInput) textHistory() ([]Message, error) {
	system, err := textBlocks(in.System)
	if err != nil {
		return nil, err
	}
	var history []Message
	var budget attachmentBudget
	imageNumber := 0
	for _, m := range in.Messages {
		blocks, err := contentBlocks(m.Content)
		if err != nil {
			return nil, err
		}
		var parts []string
		msg := Message{Role: m.Role}
		render := func(p inputPart) (string, error) {
			if p.file == nil {
				return p.text, nil
			}
			if p.file.ImageExtension() == "" {
				return "", errChatPDF
			}
			imageNumber++
			msg.Images = append(msg.Images, *p.file)
			return fmt.Sprintf("[Image %d]", imageNumber), nil
		}
		if len(history) == 0 && system != "" {
			parts = append(parts, "[System]\n"+system+"\n[Conversation]")
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if m.Role != "assistant" || b.ID == "" || b.Name == "" || len(b.Input) == 0 {
					return nil, errUnsupportedTool
				}
				parts = append(parts, fmt.Sprintf("[Tool %s %s] %s", b.Name, b.ID, b.Input))
			case "tool_result":
				if m.Role != "user" {
					return nil, errUnsupportedTool
				}
				result, err := budget.toolResult(b)
				if err != nil {
					return nil, err
				}
				var out []string
				for _, p := range result {
					s, err := render(p)
					if err != nil {
						return nil, err
					}
					out = append(out, s)
				}
				parts = append(parts, fmt.Sprintf("[Tool result %s error=%t] %s", b.ToolID, b.IsError, strings.Join(out, "\n")))
			case "thinking", "redacted_thinking":
			default:
				p, err := budget.part(b)
				if err != nil {
					return nil, err
				}
				s, err := render(p)
				if err != nil {
					return nil, err
				}
				parts = append(parts, s)
			}
		}
		msg.Content = strings.Join(parts, "\n")
		history = append(history, msg)
	}
	return history, ValidateHistory(history)
}

func (in workspaceInput) convert(protocol string) ([]byte, error) {
	responses := protocol == Responses
	p := wireObject{"model": in.Model}
	var items []wireObject
	system, err := textBlocks(in.System)
	if err != nil {
		return nil, err
	}
	if system != "" {
		if responses {
			p["instructions"] = system
		} else {
			items = append(items, wireObject{"role": "system", "content": system})
		}
	}
	var budget attachmentBudget
	for _, m := range in.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			return nil, errUnsupported
		}
		blocks, err := contentBlocks(m.Content)
		if err != nil {
			return nil, err
		}
		var parts []inputPart
		var calls []wireObject
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if m.Role != "assistant" || b.ID == "" || b.Name == "" || len(b.Input) == 0 {
					return nil, errUnsupportedTool
				}
				fn := wireObject{"name": b.Name, "arguments": string(b.Input)}
				if responses {
					fn["type"], fn["call_id"] = "function_call", b.ID
					calls = append(calls, fn)
				} else {
					calls = append(calls, wireObject{"type": "function", "id": b.ID, "function": fn})
				}
			case "tool_result":
				if m.Role != "user" {
					return nil, errUnsupportedTool
				}
				result, err := budget.toolResult(b)
				if err != nil {
					return nil, err
				}
				if b.IsError {
					if len(result) > 0 && result[0].file == nil {
						result[0].text = "[Tool error] " + result[0].text
					} else {
						result = append([]inputPart{{text: "[Tool error]"}}, result...)
					}
				}
				if responses {
					items = append(items, wireObject{"type": "function_call_output", "call_id": b.ToolID, "output": apiContent(result, true)})
				} else {
					parts = moveToolAttachments(b.ToolID, result, parts)
					items = append(items, wireObject{"role": "tool", "tool_call_id": b.ToolID, "content": apiContent(result, false)})
				}
			case "thinking", "redacted_thinking":
			default:
				part, err := budget.part(b)
				if err != nil {
					return nil, err
				}
				if m.Role != "user" && part.file != nil {
					return nil, inputError("图片和文件只能放在用户消息或工具结果中。")
				}
				parts = append(parts, part)
			}
		}
		if len(parts) > 0 || (!responses && len(calls) > 0) {
			item := wireObject{"role": m.Role, "content": apiContent(parts, responses)}
			if !responses && len(calls) > 0 {
				item["tool_calls"] = calls
			}
			items = append(items, item)
		}
		if responses {
			items = append(items, calls...)
		}
	}
	if responses {
		p["input"], p["store"], p["stream"] = items, false, true
		if in.Max > 0 {
			p["max_output_tokens"] = in.Max
		}
	} else {
		p["messages"] = items
		if in.Max > 0 {
			p["max_completion_tokens"] = in.Max
		}
	}
	if in.Temperature != nil {
		p["temperature"] = *in.Temperature
	}
	if len(in.Tools) > 0 {
		var tools []wireObject
		for _, t := range in.Tools {
			if t.Name == "" || len(t.Schema) == 0 {
				return nil, errUnsupportedTool
			}
			fn := wireObject{"name": t.Name, "description": t.Description, "parameters": t.Schema}
			if responses {
				fn["type"] = "function"
			} else {
				fn = wireObject{"type": "function", "function": fn}
			}
			tools = append(tools, fn)
		}
		p["tools"] = tools
		switch in.Choice.Type {
		case "any":
			p["tool_choice"] = "required"
		case "tool":
			fn := wireObject{"type": "function", "name": in.Choice.Name}
			if !responses {
				fn = wireObject{"type": "function", "function": wireObject{"name": in.Choice.Name}}
			}
			p["tool_choice"] = fn
		case "auto", "none":
			p["tool_choice"] = in.Choice.Type
		}
	}
	return json.Marshal(p)
}

// OpenAI adapters only emit complete tool arguments. Never offer a partial
// function call to the workspace's own tool approval UI.
func openAIReply(protocol string, data []byte) ([]wireObject, int, int, error) {
	var v struct {
		Error  *json.RawMessage
		Status string
		Usage  struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
			Input      int `json:"input_tokens"`
			Output     int `json:"output_tokens"`
		}
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Role, Content string
				Calls         []struct {
					ID, Type string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
		Output []struct {
			Type, Role, Name, Arguments, Phase, Status string
			Call                                       string `json:"call_id"`
			Content                                    []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(data, &v) != nil || v.Error != nil {
		return nil, 0, 0, errResponse
	}
	var blocks []wireObject
	addText := func(s string) {
		if s != "" {
			blocks = append(blocks, wireObject{"type": "text", "text": s})
		}
	}
	seen := map[string]bool{}
	addCall := func(id, name, args string) bool {
		block, err := toolBlock(id, name, args)
		if seen[id] || err != nil {
			return false
		}
		seen[id] = true
		blocks = append(blocks, block)
		return true
	}
	if protocol == Responses {
		if v.Status != "completed" {
			return nil, 0, 0, errIncomplete
		}
		for _, item := range v.Output {
			switch item.Type {
			case "message":
				if item.Role == "assistant" && (item.Phase == "" || item.Phase == "final_answer") {
					for _, b := range item.Content {
						if b.Type == "output_text" {
							addText(b.Text)
						}
					}
				}
			case "function_call":
				if (item.Status != "" && item.Status != "completed") || !addCall(item.Call, item.Name, item.Arguments) {
					return nil, 0, 0, errResponse
				}
			}
		}
	} else {
		if len(v.Choices) == 0 {
			return nil, 0, 0, errResponse
		}
		c := v.Choices[0]
		if c.Message.Role != "" && c.Message.Role != "assistant" || (c.Finish != "stop" && c.Finish != "tool_calls" && c.Finish != "") {
			return nil, 0, 0, errIncomplete
		}
		addText(c.Message.Content)
		if c.Finish == "tool_calls" && len(c.Message.Calls) == 0 {
			return nil, 0, 0, errIncomplete
		}
		for _, call := range c.Message.Calls {
			if call.Type != "function" || !addCall(call.ID, call.Function.Name, call.Function.Arguments) {
				return nil, 0, 0, errResponse
			}
		}
		v.Usage.Input, v.Usage.Output = v.Usage.Prompt, v.Usage.Completion
	}
	if len(blocks) == 0 {
		return nil, 0, 0, errResponse
	}
	return blocks, v.Usage.Input, v.Usage.Output, nil
}

func (in workspaceInput) reply(w http.ResponseWriter, blocks []wireObject, input, output int) {
	stop := "end_turn"
	for _, b := range blocks {
		if b["type"] == "tool_use" {
			stop = "tool_use"
		}
	}
	message := wireObject{"id": "msg_" + rand.Text(), "type": "message", "role": "assistant", "model": in.Model,
		"content": blocks, "stop_reason": stop, "stop_sequence": nil, "usage": wireObject{"input_tokens": input, "output_tokens": output}}
	if !in.Stream {
		json.NewEncoder(w).Encode(message)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name string, p wireObject) {
		p["type"] = name
		b, _ := json.Marshal(p)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
	}
	message["stop_reason"], message["content"], message["usage"] = nil, []wireObject{}, wireObject{"input_tokens": input, "output_tokens": 0}
	event("message_start", wireObject{"message": message})
	for i, b := range blocks {
		start := wireObject{"type": "text", "text": ""}
		delta := wireObject{"type": "text_delta", "text": b["text"]}
		if b["type"] == "tool_use" {
			args, _ := json.Marshal(b["input"])
			start = wireObject{"type": "tool_use", "id": b["id"], "name": b["name"], "input": wireObject{}}
			delta = wireObject{"type": "input_json_delta", "partial_json": string(args)}
		}
		event("content_block_start", wireObject{"index": i, "content_block": start})
		event("content_block_delta", wireObject{"index": i, "delta": delta})
		event("content_block_stop", wireObject{"index": i})
	}
	event("message_delta", wireObject{"delta": wireObject{"stop_reason": stop, "stop_sequence": nil}, "usage": wireObject{"output_tokens": output}})
	event("message_stop", wireObject{})
}
