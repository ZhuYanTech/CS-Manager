package localmodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"
)

const maxEvent = 64 << 10

// StreamChat calls onText synchronously for each nonempty text fragment and
// returns the joined text on success. A JSON reply is delivered in one call.
// On error, previously delivered fragments may form an incomplete reply.
func StreamChat(ctx context.Context, base, model string, history []Message, onText func(string)) (string, error) {
	return (APIKey{}).StreamChat(ctx, base, model, history, onText)
}

func (key APIKey) StreamChat(ctx context.Context, base, model string, history []Message, onText func(string)) (result string, err error) {
	defer func() { err = key.safeError(err) }()
	payload, err := chatPayload(model, history, true)
	if err != nil {
		return "", err
	}
	res, err := key.send(ctx, base, "messages", payload, "text/event-stream, application/json")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "text/event-stream" {
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return "", fmt.Errorf("local API returned an error (HTTP %d)", res.StatusCode)
		}
		return readStream(ctx, res.Body, onText, "message_stop", streamEvent)
	}
	var reply chatReply
	if err := readJSON(res, &reply); err != nil {
		return "", err
	}
	text, err := reply.text()
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if onText != nil && text != "" {
		onText(text)
	}
	return text, nil
}

// Read lines from a buffered reader so HTTP chunks can split anywhere. Count
// all wire bytes, including comments and fields ignored by the application.
func readStream(ctx context.Context, body io.Reader, onText func(string), end string, decode func(string, []byte) (*string, bool, error)) (string, error) {
	r := bufio.NewReader(body)
	var line, data bytes.Buffer
	var text strings.Builder
	var eventName string
	var afterCR, foundText bool
	eventBytes := 0
	for total := 1; ; total++ {
		b, err := r.ReadByte()
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err == io.EOF {
				return "", fmt.Errorf("local API stream ended before %s: %w", end, io.ErrUnexpectedEOF)
			}
			return "", err
		}
		if total > maxBody {
			return "", errors.New("local API response exceeds size limit")
		}
		// CR dispatches a line immediately. A following LF belongs to that
		// same line, even when it arrives in a later HTTP chunk.
		if afterCR && b == '\n' && eventBytes == 0 {
			afterCR = false
			continue
		}
		eventBytes++
		if eventBytes > maxEvent {
			return "", errors.New("local API stream event exceeds size limit")
		}
		if afterCR && b == '\n' {
			afterCR = false
			continue
		}
		afterCR = b == '\r'
		if !afterCR && b != '\n' {
			line.WriteByte(b)
			continue
		}
		if line.Len() > 0 {
			field, value, _ := bytes.Cut(line.Bytes(), []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(field) {
			case "event":
				eventName = string(value)
			case "data":
				data.Write(value)
				data.WriteByte('\n')
			}
			line.Reset()
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if data.Len() > 0 || eventName == "error" {
			fragment, done, err := decode(eventName, data.Bytes())
			if err != nil {
				return "", err
			}
			if done {
				if !foundText {
					return "", errors.New("local API returned no text in stream")
				}
				return text.String(), nil
			}
			if fragment != nil {
				foundText = true
				text.WriteString(*fragment)
				if onText != nil && *fragment != "" {
					onText(*fragment)
				}
			}
		}
		eventName = ""
		eventBytes = 0
		data.Reset()
	}
}

func streamEvent(name string, data []byte) (text *string, stop bool, err error) {
	type block struct {
		Type string
		Text *string
	}
	var event struct {
		Type         string
		ContentBlock block `json:"content_block"`
		Delta        block
		Error        struct{ Message string }
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, false, err
	}
	if event.Type == "" || (name != "" && name != event.Type) {
		return nil, false, errors.New("invalid local API stream event type")
	}
	switch event.Type {
	case "message_stop":
		return nil, true, nil
	case "error":
		return nil, false, fmt.Errorf("local API stream error: %.512q", event.Error.Message)
	case "content_block_start":
		if event.ContentBlock.Type == "text" {
			text = event.ContentBlock.Text
		} else {
			return nil, false, nil
		}
	case "content_block_delta":
		if event.Delta.Type == "text_delta" {
			text = event.Delta.Text
		} else {
			return nil, false, nil
		}
	default:
		return nil, false, nil
	}
	if text == nil {
		return nil, false, errors.New("missing text in stream event")
	}
	return text, false, nil
}
