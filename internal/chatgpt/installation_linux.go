package chatgpt

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/linuxworkspace/privatepath"
)

var (
	ErrNotInstalled = errors.New("未找到 Codex CLI。请在 Linux 本机安装官方 Codex，并用 ChatGPT 账号登录。")
	ErrUnverified   = errors.New("无法验证 Codex CLI。请检查安装路径、文件所有者和写入权限，或重新安装官方版本。")
)

func configureCommand(cmd *exec.Cmd, home, dir string) {
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}
}

// Linux installations have no macOS code signature. Trust the user's and
// root's fixed installation directories, never arbitrary PATH entries, npm
// shims, a shell, or a caller-supplied application path.
func Find(ctx context.Context, _ []string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return "", ErrUnverified
	}
	return findLinux(ctx, "/", home)
}

func findLinux(ctx context.Context, root, home string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	type candidate struct{ path, manifest string }
	var paths []candidate
	// The official installer points ~/.local/bin/codex at this versioned
	// installation. Resolve only its current release, not the public shim.
	standalone := filepath.Join(home, ".codex/packages/standalone")
	current := filepath.Join(standalone, "current")
	result := ErrNotInstalled
	if target, err := os.Readlink(current); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(standalone, target)
		}
		if filepath.Dir(target) == filepath.Join(standalone, "releases") && filepath.Clean(target) == target {
			current = target
		} else {
			result = ErrUnverified
		}
	}
	for _, path := range []string{
		filepath.Join(current, "bin/codex"), filepath.Join(current, "codex"),
		filepath.Join(home, ".local/bin/codex"), filepath.Join(root, "usr/local/bin/codex"), filepath.Join(root, "usr/bin/codex"),
	} {
		paths = append(paths, candidate{path: path})
	}

	arch, triple := "x64", "x86_64-unknown-linux-musl"
	if runtime.GOARCH == "arm64" {
		arch, triple = "arm64", "aarch64-unknown-linux-musl"
	}
	prefixes := []string{filepath.Join(home, ".local"), filepath.Join(home, ".npm-global"), filepath.Join(root, "usr/local"), filepath.Join(root, "usr")}
	// nvm keeps a separate global npm directory per Node version.
	if versions, err := os.ReadDir(filepath.Join(home, ".nvm/versions/node")); err == nil {
		for _, version := range versions {
			if version.IsDir() && strings.HasPrefix(version.Name(), "v") {
				prefixes = append(prefixes, filepath.Join(home, ".nvm/versions/node", version.Name()))
			}
		}
	}
	for _, prefix := range prefixes {
		scope := filepath.Join(prefix, "lib/node_modules/@openai")
		pkg := filepath.Join(scope, "codex")
		platform := "codex-linux-" + arch
		for _, base := range []string{filepath.Join(pkg, "node_modules/@openai", platform), filepath.Join(scope, platform), pkg} {
			for _, dir := range []string{"bin", "codex"} {
				paths = append(paths, candidate{filepath.Join(base, "vendor", triple, dir, "codex"), filepath.Join(pkg, "package.json")})
			}
		}
	}
	// Some desktop bundles include a native Codex binary. Apply the same
	// checks to it and every parent directory as to a standalone CLI.
	for _, dir := range []string{filepath.Join(root, "opt"), filepath.Join(home, ".local/share")} {
		for _, app := range []string{"ChatGPT", "Codex"} {
			resources := filepath.Join(dir, app, "resources")
			for _, name := range []string{"codex", "codex-cli/bin/codex"} {
				paths = append(paths, candidate{path: filepath.Join(resources, name)})
			}
		}
	}
	for _, cli := range paths {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := os.Lstat(cli.path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		result = ErrUnverified
		if cli.manifest != "" && !codexManifest(root, cli.manifest) {
			continue
		}
		if nativeLinuxCLI(root, cli.path) {
			return cli.path, nil
		}
	}
	return "", result
}

func trustedLinuxFile(root, path string, executable bool) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.Clean(root) != root || !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsLocal(rel) || rel == "." {
		return false
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil {
			return false
		}
		if !privatepath.Trusted(p, info) {
			return false
		}
		if p == path {
			if !info.Mode().IsRegular() || executable && info.Mode().Perm()&0111 == 0 {
				return false
			}
		} else if !info.IsDir() {
			return false
		}
		if p == root {
			return true
		}
	}
}

func codexManifest(root, path string) bool {
	if !trustedLinuxFile(root, path, false) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var pkg struct{ Name string }
	return json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&pkg) == nil && pkg.Name == "@openai/codex"
}

func nativeLinuxCLI(root, path string) bool {
	if !trustedLinuxFile(root, path, true) {
		return false
	}
	f, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Entry == 0 ||
		(f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN) ||
		!(runtime.GOARCH == "amd64" && f.Machine == elf.EM_X86_64 || runtime.GOARCH == "arm64" && f.Machine == elf.EM_AARCH64) {
		return false
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_LOAD && p.Flags&elf.PF_X != 0 && f.Entry >= p.Vaddr && f.Entry-p.Vaddr < p.Filesz {
			return true
		}
	}
	return false
}
