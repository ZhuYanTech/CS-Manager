// Package linuxcs manages an installed Claude Science CLI on Linux.
package linuxcs

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const executable = "claude-science"

// Find returns the absolute path to the first installed executable, or an empty string.
func Find() string {
	if path, err := exec.LookPath(executable); err == nil && filepath.IsAbs(path) {
		return path
	}
	dirs := []string{"/usr/local/bin", "/usr/bin", "/bin", "/opt/Claude Science"}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		dirs = append([]string{filepath.Join(home, ".local", "bin")}, dirs...)
	}
	for _, dir := range dirs {
		if path, err := exec.LookPath(filepath.Join(dir, executable)); err == nil {
			return path
		}
	}
	return ""
}

func output(ctx context.Context, path string, arg string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, arg)
	cmd.WaitDelay = 250 * time.Millisecond
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

var versionLine = regexp.MustCompile(`(?i)^(?:claude[- ]science\s+)?v?([0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[-+][a-z0-9.+-]+)?)(?:\s+\([a-z0-9 ,_-]+\))?$`)

func running(ctx context.Context, path string) (*bool, error) {
	out, err := output(ctx, path, "status")
	var state struct{ Running *bool }
	if json.Unmarshal(out, &state) == nil && state.Running != nil {
		// The CLI may report an idle daemon with a nonzero exit status.
		var exit *exec.ExitError
		if err == nil || (!*state.Running && errors.As(err, &exit) && exit.ExitCode() > 0) {
			return state.Running, nil
		}
	}
	if err == nil {
		err = errors.New("invalid Claude Science status response")
	}
	return nil, err
}

// Status returns the installed version and daemon state. A nil state means unknown.
func Status(ctx context.Context, path string) (string, *bool, error) {
	out, err := output(ctx, path, "--version")
	if err != nil {
		return "", nil, err
	}
	match := versionLine.FindStringSubmatch(strings.TrimSpace(string(out)))
	if match == nil {
		return "", nil, errors.New("invalid Claude Science version response")
	}
	state, err := running(ctx, path)
	return match[1], state, err
}

func waitState(ctx context.Context, path string, want bool, exited <-chan struct{}) error {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := running(ctx, path)
		if err == nil && *state == want {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			// Recheck once in case serve handed off to a daemon before exiting.
			if state, err := running(ctx, path); err == nil && *state == want {
				return nil
			}
			return errors.New("Claude Science serve exited before becoming ready")
		case <-ticker.C:
		}
	}
}

func browserURL(out []byte) (string, error) {
	invalid := errors.New("expected a loopback Claude Science sign-in URL")
	var target string
	for _, field := range strings.Fields(string(out)) {
		if !strings.Contains(field, "://") {
			continue
		}
		u, err := url.Parse(field)
		if err != nil || target != "" || u.User != nil || strings.ContainsAny(field, `\"'<>`) || (u.Scheme != "http" && u.Scheme != "https") {
			return "", invalid
		}
		host := strings.ToLower(u.Host)
		if port := u.Port(); port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return "", invalid
			}
			host = strings.TrimSuffix(host, ":"+port)
		}
		if host != "localhost" && host != "127.0.0.1" && host != "[::1]" {
			return "", invalid
		}
		target = field
	}
	if target == "" {
		return "", invalid
	}
	return target, nil
}

// Launch starts the daemon if needed and optionally opens a fresh sign-in URL.
func Launch(ctx context.Context, path string, browser bool) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	state, err := running(ctx, path)
	if err != nil {
		return err
	}
	if !*state {
		if err := ctx.Err(); err != nil {
			return err
		}
		cmd := exec.Command(path, "serve", "--no-browser", "--port", "8765")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		exited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(exited) }()
		if err := waitState(ctx, path, true, exited); err != nil {
			return err
		}
	}
	if !browser {
		return nil
	}
	out, err := output(ctx, path, "url")
	if err != nil {
		return errors.New("could not obtain Claude Science sign-in URL")
	}
	target, err := browserURL(out)
	if err != nil {
		return err
	}
	if err := exec.CommandContext(ctx, "xdg-open", target).Run(); err != nil {
		return errors.New("could not open the Linux browser")
	}
	return nil
}

// Stop asks the official CLI to stop the daemon and confirms that it is idle.
func Stop(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	state, err := running(ctx, path)
	if err != nil || !*state {
		return err
	}
	_, stopErr := output(ctx, path, "stop")
	if err := waitState(ctx, path, false, nil); err != nil {
		return errors.Join(stopErr, err)
	}
	return nil
}
