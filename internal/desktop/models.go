package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

const (
	chatGPTProtocol = "ChatGPT"
	magpieProtocol  = "Magpie"
)

const (
	libraryTab = iota
	magpieTab
	chatGPTTab
)

type modelPrefs struct {
	Base, Model, Protocol string
	Name                  string `json:",omitempty"`
	Effort                string `json:",omitempty"`
}

// The first entry is the preferred model. Editing never mutates saved entries.
type modelLibrary struct {
	file    string
	items   []modelPrefs
	edit    *modelEditor
	loadErr error
}

type modelEditor struct {
	index int // -1 adds an entry
	modelPrefs
	key     sessionKey
	ids     []string
	elapsed time.Duration
}

func (p modelPrefs) normalized() (modelPrefs, error) {
	p.Name = strings.TrimSpace(p.Name)
	if len(p.Name) > 120 || strings.ContainsAny(p.Name, "\r\n\t") {
		return p, errors.New("请使用简短的单行配置名称。")
	}
	if p.Protocol == chatGPTProtocol {
		if p.Base != "" || !localmodel.ValidID(p.Model) || (p.Effort != "" && (len(p.Effort) > 32 || !localmodel.ValidID(p.Effort))) {
			return p, errors.New("ChatGPT 模型配置无效。")
		}
		return p, nil
	}
	if p.Effort != "" {
		return p, errors.New("只有 ChatGPT 来源支持设置推理强度。")
	}
	resolve := localmodel.ProviderBaseURL
	if p.Protocol == magpieProtocol {
		resolve = localmodel.BaseURL
	}
	base, err := resolve(p.Base)
	if err != nil {
		return p, err
	}
	p.Base, p.Model = base, strings.TrimSpace(p.Model)
	if !localmodel.ValidID(p.Model) {
		return p, errors.New("模型 ID 应以字母或数字开头，不含空格，最多 256 个字符。")
	}
	if p.Protocol != localmodel.Anthropic && p.Protocol != localmodel.OpenAI && p.Protocol != localmodel.Responses && p.Protocol != magpieProtocol {
		return p, errors.New("请选择 API 类型。")
	}
	return p, nil
}

func defaultModel() modelPrefs {
	return modelPrefs{Protocol: localmodel.OpenAI}
}

func (m *modelLibrary) begin(i int) {
	p := defaultModel()
	if i >= 0 {
		p = m.items[i]
	} else {
		for _, item := range m.items {
			if item.Protocol != chatGPTProtocol && item.Protocol != magpieProtocol {
				p.Base, p.Protocol = item.Base, item.Protocol
				break
			}
		}
	}
	m.edit = &modelEditor{index: i, modelPrefs: p}
}

func (m *modelLibrary) updated() ([]modelPrefs, error) {
	p, err := m.edit.normalized()
	if err != nil {
		return nil, err
	}
	if i := slices.Index(m.items, p); i >= 0 && i != m.edit.index {
		return nil, errors.New("这个接口下已保存相同的模型 ID。")
	}
	next := slices.Clone(m.items)
	if m.edit.index < 0 {
		return append(next, p), nil
	}
	next[m.edit.index] = p
	return next, nil
}

func prefsFile() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "CS Manager", "models.json")
}

const maxPrefsSize = 1 << 20

func loadModels(file string) modelLibrary {
	m := modelLibrary{file: file}
	m.loadErr = m.read()
	if m.loadErr == nil && len(m.items) == 0 && m.edit == nil {
		m.begin(-1)
	}
	return m
}

func (m *modelLibrary) read() error {
	if m.file == "" {
		return errors.New("无法定位系统配置目录。")
	}
	f, err := os.Open(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPrefsSize+1))
	if err != nil {
		return err
	}
	if len(b) > maxPrefsSize {
		return errors.New("模型配置超过 1 MiB。")
	}
	b = bytes.TrimSpace(b)
	var items []modelPrefs
	switch {
	case bytes.HasPrefix(b, []byte("[")):
		if err := json.Unmarshal(b, &items); err != nil {
			return err
		}
	case bytes.HasPrefix(b, []byte("{")):
		// The previous version saved a single connection after discovery.
		var old modelPrefs
		if err := json.Unmarshal(b, &old); err != nil {
			return err
		}
		if old.Base == "" {
			return errors.New("旧配置缺少接口地址。")
		}
		if old.Protocol == "" {
			old.Protocol = localmodel.Anthropic
		}
		if _, err := old.normalized(); err != nil {
			m.edit = &modelEditor{index: -1, modelPrefs: old}
			return nil
		}
		items = []modelPrefs{old}
	default:
		return errors.New("无法识别模型配置格式。")
	}
	for i, p := range items {
		items[i], err = p.normalized()
		if err != nil {
			return fmt.Errorf("第 %d 个模型配置无效。%w", i+1, err)
		}
	}
	m.items = items
	return nil
}

func saveModels(file string, items []modelPrefs) error {
	if items == nil {
		items = []modelPrefs{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if len(b) > maxPrefsSize {
		return errors.New("模型配置超过 1 MiB，请移除不再使用的模型。")
	}
	return writePreference(file, b)
}

func writePreference(file string, b []byte) error {
	d := filepath.Dir(file)
	if err := os.MkdirAll(d, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(d, ".preference-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

func (p modelPrefs) title() string {
	if p.Name != "" {
		return p.Name
	}
	return p.Model
}

// Keep entered keys only in memory, scoped to this exact saved choice.
// Neither another endpoint nor another protocol inherits them.
func (w *window) rememberKey(p modelPrefs, key localmodel.APIKey) {
	if key.Value == "" {
		delete(w.sessionKeys, p)
		return
	}
	if w.sessionKeys == nil {
		w.sessionKeys = make(map[modelPrefs]localmodel.APIKey)
	}
	w.sessionKeys[p] = key
}

func (w *window) retainKeys(items []modelPrefs) {
	for p := range w.checked {
		if !slices.Contains(items, p) {
			delete(w.checked, p)
		}
	}
	for p := range w.sessionKeys {
		if !slices.Contains(items, p) {
			w.rememberKey(p, localmodel.APIKey{})
		}
	}
}
