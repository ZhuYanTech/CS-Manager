package localmodel

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
)

// Only fixed, local diagnostics may be shown to the workspace. Parser and
// provider errors can contain request data, credentials or filenames.
type inputError string

func (e inputError) Error() string { return string(e) }

const (
	errUnsupported     inputError = "当前接口不支持这种消息内容，请移除不兼容的内容或更换接口。"
	errUnsupportedTool inputError = "当前接口不支持这组工具或工具选择方式，请检查工具配置。"
	errImage           inputError = "图片数据无效或格式不匹配，请使用 PNG、JPEG、WebP 或静态 GIF。"
	errImageSize       inputError = "单张图片超过 5 MiB，请压缩或裁剪后重试。"
	errImageSource     inputError = "需要内嵌图片数据，无法从网址、文件路径或文件 ID 读取图片。"
	errDocument        inputError = "无法读取此文档，请直接提供文本、图片或内嵌 PDF。"
	errChatPDF         inputError = "ChatGPT 订阅通道无法直接读取 PDF，请提供页面图片、提取的文字或使用支持 PDF 的 API。"
)

func inputMessage(err error) string {
	if issue, ok := err.(inputError); ok {
		return issue.Error()
	}
	return "消息格式无效，请检查消息内容和附件。"
}

// Images arrive inline as base64. The wire limit includes the encoding,
// while the subscription's text limit only applies to the actual transcript.
const (
	maxWorkspaceRequest = 32 << 20
	maxImageBytes       = 5 << 20
	maxImagePixels      = 32 << 20
	maxAttachments      = 32
)

type blockSource struct {
	Type      string
	MediaType string `json:"media_type"`
	Data      string
}

// Attachment contains only bytes supplied in this request. In particular,
// there is no filename or path that could be interpreted as a local file.
type Attachment struct {
	mediaType string
	Data      []byte `json:"-"`
}

func (a Attachment) ImageExtension() string {
	switch a.mediaType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ""
}

type inputPart struct {
	text string
	file *Attachment
}

type attachmentBudget struct {
	count int
}

func (budget *attachmentBudget) part(b wsBlock) (inputPart, error) {
	switch b.Type {
	case "text":
		return inputPart{text: b.Text}, nil
	case "image", "document":
		// Handled below, including when nested in a tool result.
	default:
		return inputPart{}, errUnsupported
	}
	s := b.Source
	if s == nil || s.Type != "base64" {
		if b.Type == "image" {
			return inputPart{}, errImageSource
		}
		if s != nil && s.Type == "text" && s.Data != "" && (s.MediaType == "" || strings.HasPrefix(s.MediaType, "text/")) {
			return inputPart{text: s.Data}, nil
		}
		return inputPart{}, errDocument
	}
	budget.count++
	if budget.count > maxAttachments {
		return inputPart{}, inputError("单次请求最多支持 32 个内嵌附件，请分批发送。")
	}
	if b.Type == "image" && len(s.Data) > base64.StdEncoding.EncodedLen(maxImageBytes) {
		return inputPart{}, errImageSize
	}
	data, err := base64.StdEncoding.Strict().DecodeString(s.Data)
	file := &Attachment{mediaType: s.MediaType, Data: data}
	if b.Type == "document" {
		switch {
		case err != nil || len(data) == 0:
			return inputPart{}, errDocument
		case strings.HasPrefix(s.MediaType, "text/") && utf8.Valid(data):
			return inputPart{text: string(data)}, nil
		case s.MediaType != "application/pdf" || !bytes.HasPrefix(data, []byte("%PDF-")):
			return inputPart{}, errDocument
		}
	} else {
		if len(data) > maxImageBytes {
			return inputPart{}, errImageSize
		}
		if err != nil || len(data) == 0 || file.ImageExtension() == "" {
			return inputPart{}, errImage
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || s.MediaType != "image/"+format || cfg.Width <= 0 || cfg.Height <= 0 {
			return inputPart{}, errImage
		}
		if cfg.Width > maxImagePixels/cfg.Height {
			return inputPart{}, inputError("图片分辨率过高，请缩小或裁剪后重试。")
		}
	}
	return inputPart{file: file}, nil
}

func (budget *attachmentBudget) toolResult(b wsBlock) ([]inputPart, error) {
	if b.ToolID == "" {
		return nil, errUnsupportedTool
	}
	blocks, err := contentBlocks(b.Content)
	if err != nil {
		return nil, err
	}
	var parts []inputPart
	for _, block := range blocks {
		p, err := budget.part(block)
		if err != nil {
			return nil, err
		}
		parts = append(parts, p)
	}
	return parts, nil
}

// Inspect only real image blocks. A data URL mentioned in ordinary text is
// still text, even if the provider rejects that request.
func (in workspaceInput) imageStats() (images, encodedBytes int) {
	account := func(b wsBlock) {
		if b.Type == "image" && b.Source != nil && b.Source.Type == "base64" && b.Source.Data != "" {
			encodedBytes += len(b.Source.Data)
			images++
		}
	}
	for _, msg := range in.Messages {
		if len(msg.Content) == 0 || msg.Content[0] != '[' {
			continue
		}
		blocks, _ := contentBlocks(msg.Content)
		for _, b := range blocks {
			if b.Type == "tool_result" {
				nested, _ := contentBlocks(b.Content)
				for _, part := range nested {
					account(part)
				}
			} else {
				account(b)
			}
		}
	}
	return images, encodedBytes
}

// Preserve the simple string form for text-only gateways. With attachments,
// keep every caption next to its original image, including in tool output.
func apiContent(parts []inputPart, responses bool) any {
	var text []string
	for _, part := range parts {
		if part.file != nil {
			break
		}
		text = append(text, part.text)
	}
	if len(text) == len(parts) {
		return strings.Join(text, "\n")
	}
	content := make([]wireObject, 0, len(parts))
	for _, part := range parts {
		file := part.file
		if file == nil {
			kind := "text"
			if responses {
				kind = "input_text"
			}
			content = append(content, wireObject{"type": kind, "text": part.text})
			continue
		}
		url := "data:" + file.mediaType + ";base64," + base64.StdEncoding.EncodeToString(file.Data)
		var item wireObject
		switch {
		case file.mediaType == "application/pdf":
			item = wireObject{"filename": "document.pdf", "file_data": url}
			if responses {
				item["type"] = "input_file"
			} else {
				item = wireObject{"type": "file", "file": item}
			}
		case responses:
			item = wireObject{"type": "input_image", "image_url": url, "detail": "auto"}
		default:
			item = wireObject{"type": "image_url", "image_url": wireObject{"url": url, "detail": "auto"}}
		}
		content = append(content, item)
	}
	return content
}

// Chat Completions accepts only text for role=tool. Leave a matching label
// there and defer the image/file to the user message after ALL tool replies.
func moveToolAttachments(id string, result, user []inputPart) []inputPart {
	n := 0
	for i, part := range result {
		if part.file != nil {
			n++
			label := inputPart{text: fmt.Sprintf("[Attachment %d from tool result %q]", n, id)}
			result[i] = label
			user = append(user, label, part)
		}
	}
	return user
}
