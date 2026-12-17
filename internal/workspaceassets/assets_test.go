package workspaceassets

import (
	"debug/macho"
	"encoding/binary"
	"strings"
	"testing"
)

func TestRejectUnknownCLI(t *testing.T) {
	for _, input := range [][]byte{nil, []byte("#!/usr/bin/env bun\n/"), make([]byte, webStart+1)} {
		if binary, web, err := Build(input, []byte("picker")); err == nil || binary != nil || web != nil {
			t.Fatalf("accepted unknown %d-byte CLI", len(input))
		}
	}
}

func TestRewrite(t *testing.T) {
	got, err := rewrite("one two three", edit{"three", "one"}, insert("one", "!"), edit{"two", "二"})
	if err != nil || got != "one! 二 one" {
		t.Fatal(got, err)
	}
	for _, rows := range [][]edit{
		{{"missing", ""}}, {{"o", ""}}, {{"", ""}}, {{"one", ""}, {"ne", ""}},
	} {
		if _, err := rewrite("one two", rows...); err == nil {
			t.Errorf("accepted invalid anchors %v", rows)
		}
	}
	if _, err := rewrite("\xff", edit{"\xff", ""}); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestCompactEntry(t *testing.T) {
	const message = `"Not signed in, or your session has expired. Please sign out and sign in again."`
	const functions = `async function Vln(e,t){` + message + `}function tyt(){}async function _$i(e,t){}async function y$i(e,t){}`
	const helper = "enc=`def _operon_unpack(): pass`"
	entry, err := compactEntry(message + functions + helper)
	if err != nil || !strings.HasPrefix(entry, message) || strings.Count(entry, `"Model settings unavailable"`) != 1 {
		t.Fatal(entry, err)
	}
	for _, source := range []string{functions, helper, functions + helper + helper, functions + "enc=`def _operon_unpack${code}`", strings.Replace(functions, message, message+message, 1) + helper} {
		if _, err := compactEntry(source); err == nil {
			t.Errorf("accepted ambiguous or missing source in %s", source)
		}
	}
}

func TestReplacePicker(t *testing.T) {
	const dialog = "function Jtn({onClose:e}){}"
	const after = "function enn({className:e}){}"
	web := map[string][]byte{"index.js": []byte("before;" + dialog + after)}
	if err := replacePicker(web, []byte("picker;")); err != nil || string(web["index.js"]) != "before;picker;"+after {
		t.Fatal(web, err)
	}
	for _, data := range []map[string][]byte{
		{}, {"a.js": []byte(dialog)}, {"a.js": []byte(dialog + dialog + after)},
		{"a.js": []byte(dialog + after), "b.js": []byte(dialog + after)},
	} {
		if err := replacePicker(data, []byte("picker")); err == nil {
			t.Errorf("accepted missing or ambiguous dialog %v", data)
		}
	}
	for _, bad := range [][]byte{nil, {0xff}} {
		if err := replacePicker(map[string][]byte{"a.js": []byte(dialog + after)}, bad); err == nil {
			t.Fatal("accepted invalid picker")
		}
	}
}

// Only the Mach-O header, section table and final four bytes are populated.
func testMachO() []byte {
	data := make([]byte, bunStart+4)
	put := binary.LittleEndian.PutUint32
	put(data, macho.Magic64)
	put(data[4:], uint32(macho.CpuArm64))
	put(data[16:], 1)
	put(data[20:], 72+80)
	segment := data[32:]
	put(segment, uint32(macho.LoadCmdSegment64))
	put(segment[4:], 72+80)
	copy(segment[8:], "__BUN")
	put(segment[64:], 1)
	section := segment[72:]
	copy(section, "__bun")
	copy(section[16:], "__BUN")
	put(section[40:], 4)
	put(section[48:], bunStart)
	copy(data[bunStart:], "test")
	return data
}

func TestVerifySigned(t *testing.T) {
	before, signed := testMachO(), testMachO()
	signed[bunStart-1] = 1
	if err := VerifySigned(before, signed); err != nil {
		t.Fatal(err)
	}
	if err := VerifySigned(nil, signed); err == nil {
		t.Fatal("accepted missing original Mach-O")
	}
	if err := VerifySigned(before, signed[:bunStart+3]); err == nil {
		t.Fatal("accepted truncated section")
	}
	for name, offset := range map[string]int{
		"magic": 0, "architecture": 4, "section": 32 + 72, "segment": 32 + 72 + 16,
		"length": 32 + 72 + 40, "offset": 32 + 72 + 48, "content": bunStart,
	} {
		signed[offset] ^= 1
		if err := VerifySigned(before, signed); err == nil {
			t.Errorf("accepted changed %s", name)
		}
		signed[offset] ^= 1
	}
	// A second section with identical metadata must not silently win a lookup.
	put := binary.LittleEndian.PutUint32
	put(signed[20:], 72+2*80)
	segment := signed[32:]
	put(segment[4:], 72+2*80)
	put(segment[64:], 2)
	copy(segment[72+80:], segment[72:72+80])
	if err := VerifySigned(before, signed); err == nil {
		t.Fatal("accepted duplicate Bun section")
	}
}
