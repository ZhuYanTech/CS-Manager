package chatgpt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var (
	ErrNotInstalled = errors.New("未找到 ChatGPT 或 Codex 应用。")
	ErrUnverified   = errors.New("无法验证应用或内置 Codex，请安装最新版官方 ChatGPT。")
)

// Check both the sealed application and the executable that will actually run.
// CodexCLI.app's bundle ID differs from its Mach-O signing identifier.
const (
	openAI         = ` and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] and certificate leaf[field.1.2.840.113635.100.6.1.13] and certificate leaf[subject.OU] = "2DC432GLL2"`
	appRequirement = `=identifier "com.openai.codex" and info[CFBundleIdentifier] = "com.openai.codex"` + openAI
	cliRequirement = `=identifier "codex"` + openAI
	bundledCLI     = "Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"
	legacyCLI      = "Contents/Resources/codex"
)

func verifySignature(ctx context.Context, path, requirement string) bool {
	return exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", "--all-architectures", "-R", requirement, path).Run() == nil
}

// Find returns the signed executable, never a shell wrapper or a PATH lookup.
// apps contains OpenAI applications discovered by the native application list.
func Find(ctx context.Context, apps []string) (string, error) {
	dirs := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	var candidates []string
	for _, name := range []string{"ChatGPT.app", "Codex.app"} {
		for _, dir := range dirs {
			candidates = append(candidates, filepath.Join(dir, name))
		}
		for _, app := range apps {
			if strings.EqualFold(filepath.Base(app), name) {
				candidates = append(candidates, app)
			}
		}
	}
	// Include renamed applications last. Identity is established by codesign.
	return findSigned(ctx, append(candidates, apps...), verifySignature)
}

func findSigned(ctx context.Context, apps []string, verify func(context.Context, string, string) bool) (string, error) {
	result := ErrNotInstalled
	seen := make(map[string]bool)
	for _, app := range apps {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if seen[app] || !filepath.IsAbs(app) || filepath.Clean(app) != app || !strings.EqualFold(filepath.Ext(app), ".app") ||
			strings.Contains(app, "/.") || strings.Contains(strings.ToLower(app), ".app/") {
			continue
		}
		seen[app] = true
		info, err := os.Lstat(app)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		result = ErrUnverified
		if err != nil || !info.IsDir() || !verify(ctx, app, appRequirement) {
			continue
		}
		for _, rel := range []string{bundledCLI, legacyCLI} {
			cli := filepath.Join(app, rel)
			resolved, err := filepath.EvalSymlinks(cli)
			if err != nil || resolved != cli {
				continue
			}
			info, err := os.Lstat(cli)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				continue
			}
			req := cliRequirement
			if rel == bundledCLI {
				req += ` and info[CFBundleIdentifier] = "com.openai.codex.cli"`
			}
			if verify(ctx, cli, req) {
				return cli, nil
			}
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", result
}

func configureCommand(cmd *exec.Cmd, home, dir string) {
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home, "TMPDIR=" + dir}
}
