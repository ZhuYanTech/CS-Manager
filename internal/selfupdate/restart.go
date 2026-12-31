package selfupdate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/hostcmd"
	"github.com/ZhuYanTech/CS-Manager/internal/versions"
)

// Resolve npm's actual global package. Invoking "cs-manager" via PATH or
// relaunched os.Executable could select an older copy or a stale macOS bundle.
func VerifiedLaunch(ctx context.Context, version string) (*exec.Cmd, error) {
	dir, err := npmPackageDir(ctx)
	if err != nil {
		return nil, err
	}
	want, err := npmPackageVersion(dir)
	if err != nil || want != version {
		return nil, errors.New("安装的版本已变化，请重新检查更新。")
	}
	launcher := filepath.Join(dir, "bin", "cs-manager.js")
	if info, err := os.Lstat(launcher); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("未找到新版启动器，已保留当前进程。")
	}
	node, err := exec.LookPath("node")
	if err != nil && runtime.GOOS == "darwin" {
		node = filepath.Join(filepath.Dir(NPMCommand(ctx).Path), "node")
	}
	if !filepath.IsAbs(node) {
		return nil, errors.New("未找到 Node.js，请检查安装环境。")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	probe := hostcmd.Command(probeCtx, node, launcher, "--version")
	probe.Env = NPMCommand(ctx).Env
	got, err := probe.Output()
	if err != nil || strings.TrimSpace(string(got)) != version {
		return nil, errors.New("新版启动器的运行版本校验失败，已保留当前进程。")
	}
	cmd := hostcmd.Command(context.Background(), node, launcher)
	cmd.Env = probe.Env
	return cmd, nil
}

var managerCacheName = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)-[a-f0-9]{64}$`)

func PruneCaches(buildVersion string) {
	if os.Getenv("CS_MANAGER_NPM_MANAGED") != "1" || runtime.GOOS == "linux" {
		return
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	bin, err := os.Executable()
	if err != nil {
		return
	}
	entry := "cs-manager-win32-x64.exe"
	if runtime.GOOS == "darwin" {
		entry = filepath.Join("CS Manager.app", "Contents", "MacOS", "CS Manager")
	}
	pruneCache(filepath.Join(dir, "com.cretu.cs-manager.npm"), bin, entry, strings.TrimSpace(buildVersion))
}

// Only the new GUI owning the single-instance lock can retire npm caches.
// Never touch an independently installed app, the current build or a newer one.
func pruneCache(root, bin, entry, version string) {
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return
	}
	relative, err := filepath.Rel(root, bin)
	if err != nil {
		return
	}
	current, rest, ok := strings.Cut(relative, string(filepath.Separator))
	match := managerCacheName.FindStringSubmatch(current)
	if !ok || rest != entry || match == nil || match[1] != version {
		return
	}
	all, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, d := range all {
		match := managerCacheName.FindStringSubmatch(d.Name())
		if !d.IsDir() || match == nil {
			continue
		}
		if cmp, err := versions.Compare(match[1], version); err != nil || cmp >= 0 {
			continue
		}
		old := filepath.Join(root, d.Name())
		if info, err := os.Lstat(filepath.Join(old, entry)); err != nil || !info.Mode().IsRegular() {
			continue
		}
		top, _, _ := strings.Cut(entry, string(filepath.Separator))
		if contents, err := os.ReadDir(old); err != nil || len(contents) != 1 || contents[0].Name() != top || contents[0].Type()&os.ModeSymlink != 0 {
			continue
		}
		_ = os.RemoveAll(old)
	}
}
