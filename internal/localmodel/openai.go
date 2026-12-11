package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
)

func openAIRequest(ctx context.Context, base, resource string, payload []byte) (*http.Response, error) {
	address, err := endpoint(base, resource)
	if err != nil {
		return nil, err
	}
	method, accept := http.MethodGet, "application/json"
	if payload != nil {
		method, accept = http.MethodPost, "text/event-stream, application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return client.Do(req)
}

// OpenAICatalog lists the model IDs advertised by a local OpenAI-compatible API.
func OpenAICatalog(ctx context.Context, base string) ([]string, error) {
	res, err := openAIRequest(ctx, base, "models", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var page struct {
		Data    []struct{ ID string }
		HasMore bool `json:"has_more"`
	}
	if err := readJSON(res, &page); err != nil {
		return nil, err
	}
	if len(page.Data) == 0 || page.HasMore {
		return nil, errors.New("模型服务未返回完整的非空目录，可直接填写模型 ID")
	}
	ids := make([]string, 0, len(page.Data))
	for _, item := range page.Data {
		if !modelID.MatchString(item.ID) {
			return nil, errors.New("invalid model ID in catalog")
		}
		ids = append(ids, item.ID)
	}
	return ids, nil
}

type openAIChoice struct {
	Index        int
	Message      struct{ Content *string }
	Delta        struct{ Content *string }
	FinishReason string `json:"finish_reason"`
}

type openAICompletion struct {
	Choices []openAIChoice
	Error   *struct{ Message string }
}

// choice returns the requested completion. Metadata chunks may have no choices.
func (c *openAICompletion) choice() (*openAIChoice, error) {
	if c.Error != nil {
		return nil, fmt.Errorf("local API error: %.512q", c.Error.Message)
	}
	if c.Choices == nil {
		return nil, errors.New("local API completion is missing choices")
	}
	for i := range c.Choices {
		choice := &c.Choices[i]
		if choice.Index == 0 {
			if choice.FinishReason == "error" {
				return nil, errors.New("local API completion ended with an error")
			}
			return choice, nil
		}
	}
	return nil, nil
}

// OpenAIStreamChat calls onText synchronously for each nonempty fragment of
// choice zero. A JSON reply is delivered in one call. On failure, fragments
// already delivered may be incomplete and the returned text is empty.
func OpenAIStreamChat(ctx context.Context, base, model string, history []Message, onText func(string)) (string, error) {
	payload, err := chatPayload(model, history, true)
	if err != nil {
		return "", err
	}
	res, err := openAIRequest(ctx, base, "chat/completions", payload)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "text/event-stream" {
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return "", fmt.Errorf("local API returned an error (HTTP %d)", res.StatusCode)
		}
		return readStream(ctx, res.Body, onText, "[DONE]", openAIStreamEvent)
	}
	var reply openAICompletion
	if err := readJSON(res, &reply); err != nil {
		return "", err
	}
	choice, err := reply.choice()
	if err != nil {
		return "", err
	}
	if choice == nil || choice.Message.Content == nil {
		return "", errors.New("local API returned no message text")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	text := *choice.Message.Content
	if onText != nil && text != "" {
		onText(text)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return text, nil
}

func openAIStreamEvent(name string, data []byte) (*string, bool, error) {
	if name == "error" {
		return nil, false, fmt.Errorf("local API stream error: %.512q", bytes.TrimSpace(data))
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		return nil, true, nil
	}
	var chunk openAICompletion
	if err := json.Unmarshal(data, &chunk); err != nil {
		return nil, false, fmt.Errorf("invalid local API stream chunk: %w", err)
	}
	choice, err := chunk.choice()
	if err != nil || choice == nil {
		return nil, false, err
	}
	return choice.Delta.Content, false, nil
}
