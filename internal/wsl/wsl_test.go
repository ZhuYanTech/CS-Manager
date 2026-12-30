package wsl

import (
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

const listing = "  NAME                    STATE           VERSION\r\n" +
	"  Debian  Work            Stopped         2\r\n" +
	"  docker-desktop          Running         2\r\n" +
	"  Docker-Desktop-Data     Stopped         2\r\n" +
	"  Old Linux               Stopped         1\r\n" +
	"* 科研 Ubuntu             Running         2\r\n"

func TestDistros(t *testing.T) {
	var wide []byte
	for _, u := range utf16.Encode([]rune(listing)) {
		wide = binary.LittleEndian.AppendUint16(wide, u)
	}
	for _, input := range [][]byte{[]byte(listing), wide, append([]byte{0xff, 0xfe}, wide...)} {
		want := []string{"科研 Ubuntu", "Debian  Work"}
		if got := distros(input); !reflect.DeepEqual(got, want) {
			t.Fatalf("distros = %q, want %q", got, want)
		}
	}
}

func TestSelectedLaunch(t *testing.T) {
	const name = `Lab $(touch BAD); "&"`
	const target = "http://localhost:8765/?nonce=example&a=b"
	for _, alreadyRunning := range []bool{false, true} {
		ready := alreadyRunning
		opened := false
		var calls []string
		run := func(ctx context.Context, args ...string) ([]byte, error) {
			if reflect.DeepEqual(args, []string{"--list", "--verbose"}) {
				return []byte(listing + "  " + name + "     Stopped     2\n"), nil
			}
			if len(args) != 6 || !reflect.DeepEqual(args[:5], []string{"--distribution", name, "--exec", "/bin/sh", "-c"}) || strings.Contains(args[5], name) {
				t.Fatalf("unsafe or incorrect command: %q", args)
			}
			calls = append(calls, args[5])
			switch args[5] {
			case probe:
				return []byte("claude-science 0.1.76\n"), nil
			case status:
				if ready {
					return []byte(`{"running": true}`), nil
				}
				return []byte(`{"running": false}`), nil
			case start:
				ready = true
				return nil, nil
			case login:
				return []byte(target), nil
			}
			t.Fatalf("unexpected script %q", args[5])
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := Launch(ctx, run, name, func(s string) error { opened = s == target; return nil })
		cancel()
		want := []string{probe, status, login}
		if !alreadyRunning {
			want = []string{probe, status, start, status, login}
		}
		if err != nil || !opened || !reflect.DeepEqual(calls, want) {
			t.Fatalf("running=%t opened=%t calls=%q err=%v", alreadyRunning, opened, calls, err)
		}
	}
}

func TestRejectUnregisteredSelection(t *testing.T) {
	for _, name := range []string{"", "--exec", "Old Linux", "docker-desktop", "Ubuntu; whoami", "a\nb"} {
		run := func(ctx context.Context, args ...string) ([]byte, error) {
			if !reflect.DeepEqual(args, []string{"--list", "--verbose"}) {
				t.Fatalf("unexpected execution for %q", name)
			}
			return []byte(listing), nil
		}
		if Launch(context.Background(), run, name, nil) == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestScanReusesRegistrationList(t *testing.T) {
	lists := 0
	names, found, err := Scan(t.Context(), func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] == "--list" {
			lists++
			return []byte(listing), nil
		}
		if args[1] != "科研 Ubuntu" {
			t.Fatal(args)
		}
		return []byte("claude-science 0.1.76 (release)\n"), nil
	}, "科研 Ubuntu")
	if err != nil || lists != 1 || len(names) != 2 || len(found) != 1 || found[0].Version != "0.1.76" {
		t.Fatal(lists, names, found, err)
	}
}

func TestDetectSkipsMissingCLI(t *testing.T) {
	found, err := Detect(context.Background(), func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] == "--list" {
			return []byte(listing), nil
		}
		if args[1] == "Debian  Work" {
			return []byte("1.2.3-beta.1\n"), nil
		}
		return nil, errors.New("command missing")
	}, "")
	if err != nil || !reflect.DeepEqual(found, []Installation{{"Debian  Work", "1.2.3-beta.1"}}) {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestLoginURL(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]"} {
		s := "http://" + host + ":8765/?nonce=a%2Fb&state=c"
		if got, err := loginURL([]byte(s + "\n")); err != nil || got != s {
			t.Errorf("valid loopback URL rejected for %s", host)
		}
	}
	for _, s := range []string{
		"file:///C:/test", "javascript:alert(1)", "https://example.org:8765/secret",
		"http://localhost.example:8765/secret", "http://localhost:8765@evil.test/secret",
		"http://evil.test@localhost:8765/secret", `http://evil.test\@localhost:8765/secret`,
		"http://localhost:8765/%zzsecret", "http://localhost:8765/secret http://localhost:8765/again",
	} {
		if got, err := loginURL([]byte(s)); got != "" || err != badURL {
			t.Error("invalid URL was accepted or exposed in diagnostics")
		}
	}
}
