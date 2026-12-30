package localmodel

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Images are supplied separately to the CLI. Content keeps their numbered
// positions in the transcript, including within tool results.
type Message struct {
	Role    string       `json:"role"`
	Content string       `json:"content"`
	Images  []Attachment `json:"-"`
}

var (
	errResponse   = errors.New("未收到有效的文本回复，请检查模型和接口协议。")
	errIncomplete = errors.New("模型回复未完成，请缩短问题后重试。")
)

// ValidateHistory bounds the explicit conversation sent to the subscription.
// The callback accepts user and assistant roles only.
func ValidateHistory(history []Message) error {
	if len(history) == 0 || history[len(history)-1].Role != "user" {
		return inputError("缺少需要模型处理的用户消息或工具结果。")
	}
	// The byte limit alone would allow a million tiny message objects.
	if len(history) > 4096 {
		return inputError("对话条数过多，请新建对话。")
	}
	total := 0
	for _, m := range history {
		if !utf8.ValidString(m.Content) {
			return inputError("消息包含无效的文本编码。")
		}
		if m.Role != "user" && m.Role != "assistant" || strings.TrimSpace(m.Content) == "" {
			return inputError("对话中包含空消息或不支持的角色。")
		}
		total += len(m.Content)
		if total > maxBody {
			return inputError("对话文本超过 1 MiB，请新建对话或缩短内容。")
		}
	}
	return nil
}

// Responses can fail after a 200 and partial text deltas. Only accept the
// final response object from a completed event, never an unfinished stream.
func completedEvent(r io.Reader) (json.RawMessage, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(nil, maxProviderBody)
	var data []byte
	var name string
	for scan.Scan() {
		line := scan.Bytes()
		if field, ok := bytes.CutPrefix(line, []byte("event:")); ok {
			name = strings.TrimSpace(string(field))
		}
		if field, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			data = append(data, field...)
			data = append(data, '\n')
		}
		if len(line) != 0 {
			continue
		}
		if len(data) == 0 {
			name = ""
			continue
		}
		var event struct {
			Type     string
			Response json.RawMessage
			Error    *json.RawMessage
		}
		if json.Unmarshal(data, &event) != nil || event.Error != nil {
			return nil, errResponse
		}
		// Some gateways supply the type only on the SSE event line.
		if event.Type == "" {
			event.Type = name
		} else if name != "" && name != "message" && name != event.Type {
			return nil, errResponse
		}
		name = ""
		data = data[:0]
		switch event.Type {
		case "response.completed":
			return event.Response, nil
		case "response.failed", "response.incomplete", "response.cancelled", "error":
			return nil, errIncomplete
		}
	}
	return nil, errIncomplete
}
