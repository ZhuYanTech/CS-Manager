// Package wsl discovers Claude Science installations in registered WSL2 distros.
package wsl

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

type Run func(context.Context, ...string) ([]byte, error)

type Installation struct {
	Distro  string
	Version string
}

var row = regexp.MustCompile(`^(.*\S)\s{2,}(\S+(?: \S+)*)\s+([12])$`)
var version = regexp.MustCompile(`(?i)^(?:claude[- ]science\s+)?v?([0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[-+][a-z0-9.+-]+)?)(?:\s+\([a-z0-9 ,_-]+\))?$`)

func decode(raw []byte) string {
	text := string(raw)
	if len(raw) >= 2 && (raw[1] == 0 || string(raw[:2]) == "\xff\xfe") {
		var units []uint16
		for i := 0; i+1 < len(raw); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(raw[i:]))
		}
		text = string(utf16.Decode(units))
	}
	return strings.TrimPrefix(text, "\ufeff")
}

func distros(raw []byte) []string {
	var names []string
	for _, line := range strings.Split(decode(raw), "\n") {
		line = strings.TrimSpace(line)
		primary := strings.HasPrefix(line, "*")
		m := row.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(line, "*")))
		if m == nil || m[3] != "2" || !safeName(m[1]) || m[2] == "Installing" || m[2] == "Uninstalling" || m[2] == "Converting" {
			continue
		}
		if primary {
			names = append([]string{m[1]}, names...)
		} else {
			names = append(names, m[1])
		}
	}
	return names
}

func safeName(name string) bool {
	lower := strings.ToLower(name)
	return name != "" && lower != "docker-desktop" && lower != "docker-desktop-data" && !strings.HasPrefix(name, "-") && strings.IndexFunc(name, unicode.IsControl) < 0
}

const pathSetup = `export PATH="$HOME/.local/share/cs-manager/bin:$HOME/.local/bin:$PATH"; `
const probe = pathSetup + `exec claude-science --version`
const status = pathSetup + `exec claude-science status`

// WSL2 distros can share localhost. Refuse an occupied port when the selected
// distro reports no running daemon, as the reference launcher does.
const start = pathSetup + `command -v setsid >/dev/null && test -x /bin/bash || exit 1
if /bin/bash -c 'exec 3<>/dev/tcp/127.0.0.1/8765' 2>/dev/null; then exit 1; fi
setsid claude-science serve --no-browser --port 8765 </dev/null >/dev/null 2>&1 &`
const login = pathSetup + `exec claude-science url`

func inDistro(ctx context.Context, run Run, distro, script string) ([]byte, error) {
	return execute(ctx, run, "--distribution", distro, "--exec", "/bin/sh", "-c", script)
}

// Detect returns installations in default-first order. Passing a distro selects
// that exact registered WSL2 name without probing any other distribution.
func Detect(ctx context.Context, run Run, selected string) ([]Installation, error) {
	_, found, err := Scan(ctx, run, selected)
	return found, err
}

// Scan uses one registration snapshot for both the picker and CLI probes.
func Scan(ctx context.Context, run Run, selected string) ([]string, []Installation, error) {
	names, err := List(ctx, run)
	if err != nil {
		return nil, nil, err
	}
	var found []Installation
	for _, name := range names {
		if selected != "" && selected != name {
			continue
		}
		if v := InstalledVersion(ctx, run, name); v != "" {
			found = append(found, Installation{name, v})
		}
	}
	return names, found, ctx.Err()
}

// InstalledVersion reads the CLI version for a name from the current snapshot.
func InstalledVersion(ctx context.Context, run Run, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := inDistro(ctx, run, name, probe)
	if m := version.FindStringSubmatch(strings.TrimSpace(string(raw))); err == nil && m != nil {
		return m[1]
	}
	return ""
}

// Running distinguishes an idle runtime from an unavailable or malformed status response.
func Running(ctx context.Context, run Run, name string) (*bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, _ := inDistro(ctx, run, name, status)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var state struct{ Running *bool }
	if json.Unmarshal(out, &state) != nil || state.Running == nil {
		return nil, errors.New("无法确认 WSL 中的 CS 服务状态")
	}
	return state.Running, nil
}

var badURL = errors.New("Claude Science did not return a valid loopback sign-in URL")

func loginURL(raw []byte) (string, error) {
	var result string
	for _, field := range strings.Fields(string(raw)) {
		if !strings.Contains(field, "://") {
			continue
		}
		u, err := url.Parse(field)
		if err != nil || result != "" || u.User != nil || strings.ContainsAny(field, `\"'<>`) || (u.Scheme != "http" && u.Scheme != "https") {
			return "", badURL
		}
		switch strings.ToLower(u.Host) {
		case "localhost:8765", "127.0.0.1:8765", "[::1]:8765":
			result = field
		default:
			return "", badURL
		}
	}
	if result == "" {
		return "", badURL
	}
	return result, nil
}

// Launch rechecks the selected installation before requesting a fresh URL.
func Launch(ctx context.Context, run Run, name string, open func(string) error) error {
	if !safeName(name) {
		return errors.New("select an installed WSL2 distribution")
	}
	found, err := Detect(ctx, run, name)
	if err != nil || len(found) == 0 {
		return errors.New("Claude Science was not detected in the selected WSL2 distribution")
	}
	if found[0].Version != supportedVersion {
		return errors.New("请先安装官方 Claude Science " + supportedVersion)
	}
	active, err := Running(ctx, run, name)
	if err != nil {
		return err
	}
	if !*active {
		if _, err := inDistro(ctx, run, name, start); err != nil {
			return errors.New("could not start Claude Science in WSL2")
		}
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			active, err := Running(ctx, run, name)
			if err == nil && *active {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}
	raw, err := inDistro(ctx, run, name, login)
	if err != nil {
		return badURL
	}
	target, err := loginURL(raw)
	if err != nil {
		return err
	}
	if err := open(target); err != nil {
		return errors.New("could not open the Windows browser")
	}
	return nil
}
