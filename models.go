package main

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

	"github.com/Cretu/CS-Manager/internal/localmodel"
)

type modelPrefs struct{ Base, Model, Protocol string }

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
	key sessionKey
	ids []string
}

func (p modelPrefs) normalized() (modelPrefs, error) {
	base, err := localmodel.BaseURL(p.Base)
	if err != nil {
		return p, err
	}
	p.Base, p.Model = base, strings.TrimSpace(p.Model)
	if !localmodel.ValidID(p.Model) {
		return p, errors.New("模型 ID 应以字母或数字开头，不含空格，最多 256 个字符。")
	}
	if p.Protocol != localmodel.Anthropic && p.Protocol != localmodel.OpenAI {
		return p, errors.New("请选择接口协议。")
	}
	return p, nil
}

func (m *modelLibrary) begin(i int) {
	p := modelPrefs{Base: "http://127.0.0.1:3425/v1", Protocol: localmodel.Anthropic}
	if i >= 0 {
		p = m.items[i]
	} else if len(m.items) > 0 {
		p.Base, p.Protocol = m.items[0].Base, m.items[0].Protocol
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
	d := filepath.Dir(file)
	if err := os.MkdirAll(d, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(d, ".models-*")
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
