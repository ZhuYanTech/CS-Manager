package workspaceassets

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	indexScript = "index-hy9frvzd.js"
)

func webFiles(data, picker []byte) (map[string][]byte, error) {
	web, err := unpackWeb(data)
	if err != nil {
		return nil, err
	}
	if err := replacePicker(web, picker); err != nil {
		return nil, err
	}
	// WKDownload exposes only an anchor's initial URL, so the native window
	// cannot safely follow ordinary HTTP downloads. Force this private web build
	// through its authenticated fetch + Blob branch; the window then accepts only
	// same-origin Blob URLs and keeps redirect handling inside fetch.
	key := "assets/" + indexScript
	text, err := rewrite(string(web[key]), edit{
		`static canAnchorDownload(){if(hI())return!1;const t=ku();if(t===""||t.startsWith("/")&&!t.startsWith("//"))return!0;try{return new URL(t).origin===window.location.origin}catch{return!1}}`,
		`static canAnchorDownload(){return!1}`,
	})
	if err != nil {
		return nil, err
	}
	web[key] = []byte(text)
	return relabel(web)
}

// Only the pre-grant dialog changes. Existing grants still use the native
// browser and all permission changes go through the original hostAccess API.
func replacePicker(web map[string][]byte, picker []byte) error {
	if !utf8.Valid(picker) || len(bytes.TrimSpace(picker)) == 0 {
		return errors.New("文件夹选择器脚本无效")
	}
	const start = `function Jtn({onClose:e})`
	const end = `function enn({className:e})`
	var main string
	for name, content := range web {
		if strings.HasSuffix(name, ".js") && bytes.Contains(content, []byte(start)) {
			if main != "" {
				return errors.New("多个 Web 脚本包含文件夹选择器")
			}
			main = name
		}
	}
	text := string(web[main])
	i := strings.Index(text, start)
	if i < 0 || strings.Count(text, start) != 1 {
		return errors.New("未找到唯一的文件夹选择器")
	}
	j := strings.Index(text[i:], end)
	if j < 0 {
		return errors.New("文件夹选择器边界不匹配")
	}
	updated, err := rewrite(text, edit{text[i : i+j], string(picker)})
	if err != nil {
		return err
	}
	web[main] = []byte(updated)
	return nil
}
