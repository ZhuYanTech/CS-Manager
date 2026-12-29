package managere2e

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	archiveSHA256 = "c264e5fd446bd4783864f5041c5218914d5fee18d683f87098839ed614b480eb"
	archiveCDHash = "14bcf43a0bcd02409837a8b84cf6bd74b3e48b21"
)

// CS_MANAGER_E2E=install requires an explicit fixture. The Manager only sees
// the private copy and a fresh installation directory inside the test root.
func (m *manager) stageArchive() {
	m.t.Helper()
	path := os.Getenv("CS_TEST_SIGNED_ARCHIVE")
	m.require(filepath.IsAbs(path), "set CS_TEST_SIGNED_ARCHIVE to the absolute path of the signed arm64 ZIP")
	src, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	m.check(err)
	defer src.Close()
	info, err := src.Stat()
	m.check(err)
	m.require(info.Mode().IsRegular() && info.Size() == 207663498, "unexpected ZIP file type or size")
	dir := filepath.Join(m.root, "support", "archives", "0.1.76-806773b6")
	m.check(os.MkdirAll(dir, 0700))
	dst, err := os.OpenFile(filepath.Join(dir, "Claude-Science-Desktop-darwin-arm64.zip"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	m.check(err)
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(dst, hash), src)
	m.check(errors.Join(err, dst.Close()))
	m.require(hex.EncodeToString(hash.Sum(nil)) == archiveSHA256, "fixture does not match the archived official ZIP")
}

func (m *manager) feedChecks() int {
	m.t.Helper()
	b, err := os.ReadFile(filepath.Join(m.root, "feed-checks"))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	m.check(err)
	m.require(strings.Trim(string(b), "F") == "", "unexpected request during offline installation")
	return len(b)
}

func (m *manager) verifyInstallation(app string) os.FileInfo {
	m.t.Helper()
	info, err := os.Lstat(app)
	m.check(err)
	m.require(info.IsDir(), "expected an installed app directory")
	resolved, err := filepath.EvalSymlinks(app)
	m.check(err)
	m.require(resolved == app, "installation escaped the temporary directory")
	plist := filepath.Join(app, "Contents", "Info.plist")
	version, err := exec.CommandContext(m.ctx, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", plist).Output()
	m.check(err)
	m.require(strings.TrimSpace(string(version)) == "0.1.76", "unexpected installed version")
	const publisher = `=identifier "com.anthropic.claudescience" and anchor apple generic and certificate leaf[subject.OU] = "Q6L2SF6YDW"`
	m.check(exec.CommandContext(m.ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", "--architecture", "arm64", "-R", publisher, app).Run())
	details, err := exec.CommandContext(m.ctx, "/usr/bin/codesign", "-dvvv", app).CombinedOutput()
	m.check(err)
	m.require(strings.Contains(string(details), "\nCDHash="+archiveCDHash+"\n"), "unexpected installed signing fingerprint")
	return info
}

func (m *manager) testOfflineInstall() map[string]any {
	m.t.Helper()
	m.stageArchive()
	dir := filepath.Join(m.root, "uninstalled")
	m.check(os.Mkdir(dir, 0700))
	app := filepath.Join(dir, "Claude Science.app")
	m.launch("install", false)
	m.until("one-click installer", func(nodes tree) bool {
		return nodes.enabled("install").Label == "一键安装" && nodes.mentions("未安装") && m.feedChecks() > 0
	})
	m.checkLauncher()
	nodes := m.nodes()
	m.require(nodes.enabled("workspace-window").ID == "" && nodes.enabled("workspace-browser").ID == "", "launcher enabled before installation")
	_, err := os.Lstat(app)
	m.require(errors.Is(err, os.ErrNotExist), "expected an empty installation directory")
	m.capture(m.main, "install-missing")
	m.press("install")
	m.wait("signed offline installation", 90*time.Second, func() bool {
		nodes := m.nodes()
		return nodes.mentions("0.1.76") && nodes.enabled("workspace-window").ID != "" &&
			nodes.enabled("workspace-browser").ID != "" && nodes.enabled("install").ID == ""
	})
	m.checkLauncher()
	m.capture(m.main, "install-complete")
	installed := m.verifyInstallation(app)

	m.press("settings")
	m.pressLabel("安装管理")
	verified := func(nodes tree) bool {
		return nodes.mentions("本地归档 0.1.76") && nodes.mentions("官方签名") && nodes.mentions(app) &&
			nodes.enabled("check").ID != "" && nodes.enabled("install").ID == ""
	}
	m.until("archived signed build", verified)
	before := m.feedChecks()
	m.press("check")
	m.until("repeat offline check", func(nodes tree) bool { return m.feedChecks() > before && verified(nodes) })
	m.require(os.SameFile(installed, m.verifyInstallation(app)), "version check replaced the installed app")
	m.capture(m.main, "install-rechecked")
	m.pressLabel("返回首页")
	m.field("workspace-window")
	m.require(m.stopped() && m.window("page").ID == 0, "installation started a workspace")
	_, err = os.Lstat(filepath.Join(m.root, "home", ".claude-science", "operon.lock"))
	m.require(errors.Is(err, os.ErrNotExist), "installation started a daemon")
	return map[string]any{
		"offline_install": "passed", "version": "0.1.76", "cdhash": archiveCDHash,
		"zip_sha256": archiveSHA256, "offline_manifest_attempts": m.feedChecks(), "repeat_check": "passed",
	}
}
