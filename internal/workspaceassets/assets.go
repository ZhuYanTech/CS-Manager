// Package workspaceassets prepares a private runtime from the pinned macOS
// arm64 or Linux x64 0.1.76 CLI. The macOS caller verifies and signs bundles.
package workspaceassets

import (
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// CLIHash identifies the only accepted macOS source executable.
	CLIHash  = "a19b46594710cb3d00192d3a66100d546f6e8d8638675d7b77001f94118494e2"
	bunStart = 88227840
	jsStart  = bunStart + 8
	jsEnd    = 105110352
	webStart = 106799255
)

// Build reuses original's storage on success. It only changes the fixed-size
// Bun entry slot. The returned web keys are relative to the private web root.
func Build(original, picker []byte) (binary []byte, web map[string][]byte, err error) {
	if len(original) <= webStart || fmt.Sprintf("%x", sha256.Sum256(original)) != CLIHash {
		return nil, nil, errors.New("Claude Science 0.1.76 CLI 指纹不匹配")
	}
	if !bytes.HasPrefix(original[jsStart:], []byte("#!/usr/bin/env bun\n/")) ||
		!bytes.HasPrefix(original[jsEnd:], []byte("\x00// @bun")) {
		return nil, nil, errors.New("Bun 脚本边界不匹配")
	}
	if _, err := bunSection(original); err != nil {
		return nil, nil, err
	}
	slot := original[jsStart:jsEnd]
	entry, err := cliSource(string(slot))
	if err != nil {
		return nil, nil, fmt.Errorf("构建 Bun 脚本失败: %w", err)
	}
	if len(entry) > len(slot) {
		return nil, nil, fmt.Errorf("Bun 脚本超出原始空间 %d 字节", len(entry)-len(slot))
	}
	web, err = webFiles(original[webStart:], picker)
	if err != nil {
		return nil, nil, fmt.Errorf("构建 Web 资源失败: %w", err)
	}
	copy(slot, entry)
	for i := len(entry); i < len(slot); i++ {
		slot[i] = ' '
	}
	return original, web, nil
}

func bunSection(data []byte) ([]byte, error) {
	f, err := macho.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取 Mach-O 失败: %w", err)
	}
	defer f.Close()
	if f.Magic != macho.Magic64 || f.ByteOrder != binary.LittleEndian || f.Cpu != macho.CpuArm64 {
		return nil, errors.New("需要 arm64 Mach-O 文件")
	}
	var bun []byte
	for _, section := range f.Sections {
		if section.Seg != "__BUN" || section.Name != "__bun" {
			continue
		}
		if bun != nil || section.Offset != bunStart || len(data) <= bunStart ||
			section.Size == 0 || section.Size > uint64(len(data)-bunStart) {
			return nil, errors.New("Mach-O 的 Bun 段布局不匹配")
		}
		bun = data[bunStart : bunStart+section.Size]
	}
	if bun == nil {
		return nil, errors.New("Mach-O 缺少 Bun 段")
	}
	return bun, nil
}

// VerifySigned checks that signing preserved the location, length and contents
// of the entire __BUN,__bun section, including the embedded archive.
func VerifySigned(binary, signed []byte) error {
	before, err := bunSection(binary)
	if err != nil {
		return err
	}
	after, err := bunSection(signed)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, after) {
		return errors.New("签名改变了 Bun 段")
	}
	return nil
}

type edit struct{ old, new string }

func insert(anchor, code string) edit { return edit{anchor, anchor + code} }

// Check every anchor against the same source, then copy the large script once.
func rewrite(source string, changes ...edit) (string, error) {
	if !utf8.ValidString(source) {
		return "", errors.New("脚本包含无效 UTF-8")
	}
	type match struct {
		at int
		edit
	}
	matches := make([]match, 0, len(changes))
	length := len(source)
	for _, change := range changes {
		i := strings.Index(source, change.old)
		if i < 0 || change.old == "" || strings.Contains(source[i+len(change.old):], change.old) {
			return "", fmt.Errorf("未找到唯一脚本片段 %.80q", change.old)
		}
		matches = append(matches, match{i, change})
		length += len(change.new) - len(change.old)
	}
	slices.SortFunc(matches, func(a, b match) int { return a.at - b.at })
	var out strings.Builder
	out.Grow(max(length, 0))
	pos := 0
	for _, m := range matches {
		if m.at < pos {
			return "", errors.New("脚本片段重叠")
		}
		out.WriteString(source[pos:m.at])
		out.WriteString(m.new)
		pos = m.at + len(m.old)
	}
	out.WriteString(source[pos:])
	return out.String(), nil
}
