package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const releaseBase = "https://storage.googleapis.com/operon-dist-cf94a20e-f71c-413c-bd00-9e12b1fedf59/operon-releases/"
const publisher = `=identifier "com.anthropic.claudescience" and anchor apple generic and certificate leaf[subject.OU] = "Q6L2SF6YDW"`

type officialRelease struct {
	Version string
	URL     string
	// Deliberately private. A network response cannot select a local file.
	fromArchive bool
}
type exchangeReceipt struct {
	Before, After appIdentity
	Target        string
}

func trustedAsset(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, releaseBase) || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || u.User != nil || path.Clean(u.Path) != u.Path {
		return false
	}
	rest := strings.TrimPrefix(raw, releaseBase)
	parts := strings.Split(rest, "/")
	return len(parts) == 2 && parts[0] != "" && parts[1] == "Claude-Science-Desktop-darwin-arm64.zip"
}

var releaseHTTP = &http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func getRelease(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	r, err := releaseHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("官方更新源返回 HTTP %d", r.StatusCode)
	}
	return r, nil
}
func parseFeed(raw []byte) (officialRelease, error) {
	var feed struct {
		CurrentRelease string
		Releases       []struct {
			Version  string
			UpdateTo officialRelease
		}
	}
	if len(raw) > 1<<20 || json.Unmarshal(raw, &feed) != nil {
		return officialRelease{}, errors.New("更新清单无效")
	}
	if _, err := versionParts(feed.CurrentRelease); err != nil {
		return officialRelease{}, err
	}
	var result officialRelease
	for _, r := range feed.Releases {
		if r.Version != feed.CurrentRelease {
			continue
		}
		if result.URL != "" || r.UpdateTo.Version != r.Version || !trustedAsset(r.UpdateTo.URL) {
			return officialRelease{}, errors.New("更新清单中的版本或下载地址无效")
		}
		result = r.UpdateTo
	}
	if result.URL == "" {
		return result, errors.New("未找到当前官方 arm64 安装包")
	}
	return result, nil
}
func fetchMacFeed(ctx context.Context) ([]byte, error) {
	timeout := 20 * time.Second
	if file, err := officialArchivePath(); err == nil {
		if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() {
			timeout = 5 * time.Second
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := getRelease(ctx, releaseBase+"app-update-darwin-arm64.json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
}

func latestRelease(ctx context.Context) (officialRelease, error) {
	b, err := fetchMacFeed(ctx)
	if err == nil {
		// An invalid or untrusted manifest is not evidence of an outage.
		return parseFeed(b)
	}
	if ctx.Err() != nil {
		return officialRelease{}, ctx.Err()
	}
	if verifyErr := copyOfficialArchive(ctx, io.Discard); verifyErr != nil {
		if errors.Is(verifyErr, os.ErrNotExist) {
			return officialRelease{}, err
		}
		return officialRelease{}, verifyErr
	}
	return officialRelease{Version: pinnedVersion, URL: officialArchiveURL, fromArchive: true}, nil
}

func identifyApp(app string) (appIdentity, error) {
	var id appIdentity
	resolved, err := filepath.EvalSymlinks(app)
	if err != nil || resolved != filepath.Clean(app) {
		return id, fmt.Errorf("无法核实应用目录 %s", app)
	}
	plist := filepath.Join(app, "Contents/Info.plist")
	field := func(key string) string {
		b, _ := exec.Command("/usr/bin/plutil", "-extract", key, "raw", plist).Output()
		return strings.TrimSpace(string(b))
	}
	if field("CFBundleIdentifier") != "com.anthropic.claudescience" {
		return id, errors.New("不是 Claude Science 应用包")
	}
	id.Version = field("CFBundleShortVersionString")
	if _, err := versionParts(id.Version); err != nil {
		return id, err
	}
	args := []string{"--verify", "--deep", "--strict", "--architecture", "arm64"}
	// The publisher check already verifies the entire bundle. Only fall back to
	// a generic integrity check when identifying a locally signed installation.
	id.Official = exec.Command("/usr/bin/codesign", append(args, "-R", publisher, app)...).Run() == nil
	if !id.Official && exec.Command("/usr/bin/codesign", append(args, app)...).Run() != nil {
		return id, errors.New("应用包没有通过完整性校验")
	}
	b, err := exec.Command("/usr/bin/codesign", "-dvvv", app).CombinedOutput()
	if err != nil {
		return id, err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if hash, ok := strings.CutPrefix(line, "CDHash="); ok {
			id.CDHash = hash
		}
	}
	if id.CDHash == "" {
		return id, errors.New("未找到签名指纹")
	}
	return id, nil
}
func appRunning(app string) (bool, error) {
	running, _, err := macProcessState(app)
	return running, err
}
func macProcessList() (string, error) {
	b, err := exec.Command("/bin/ps", "-axww", "-o", "comm=").Output()
	return string(b), err
}
func macProcessState(app string) (bool, bool, error) {
	b, err := macProcessList()
	if err != nil {
		return false, false, err
	}
	any, desktop := processesAt(app, b)
	return any, desktop, nil
}

func processesAt(app, list string) (anyRunning, desktop bool) {
	if app == "" {
		return false, false
	}
	for line := range strings.SplitSeq(list, "\n") {
		executable := strings.TrimSpace(line)
		if strings.HasPrefix(executable, app+"/") {
			anyRunning = true
			if executable == app+"/Contents/MacOS/ClaudeScience" {
				desktop = true
			}
		}
	}
	return
}
func requireStopped(app string) error {
	running, err := appRunning(app)
	if err != nil {
		return err
	}
	if running {
		return errors.New("Claude Science 桌面或后台正在运行。请在任务结束后正常退出并停止保活，再重试。")
	}
	return nil
}
func checkMacInstallation(ctx context.Context, app string) (updateState, error) {
	s := updateState{ChannelAvailable: true}
	if _, err := os.Lstat(app); errors.Is(err, os.ErrNotExist) {
		return s, nil
	} else if err != nil {
		s.DetectedPath = app // Inaccessible is not the same as absent.
		return s, err
	}
	s.DetectedPath = app
	var err error
	s.Installed, err = identifyApp(app)
	if err != nil {
		s.Installed = appIdentity{}
		return s, err
	}
	return inspectMacInstallation(ctx, app, s.Installed)
}

// The caller has just authenticated this bundle in the same scan.
func inspectMacInstallation(ctx context.Context, app string, id appIdentity) (updateState, error) {
	s := updateState{ChannelAvailable: true, DetectedPath: app, Installed: id}
	_, before, _ := matchingBackup(backupRoot(app), app, s.Installed, false)
	s.backupVersion = before.Version
	var err error
	s.Running, s.DesktopRunning, err = macProcessState(app)
	if err == nil && s.Installed.Official {
		if cli, e := bundledCLI(app); e == nil {
			if active, e := instanceRunning(ctx, cli); e == nil {
				s.LocalRunning = &active
				s.Running = s.Running || active
			}
		}
	}
	return s, err
}

func localInstallState(app string) (updateState, error) {
	return checkOfficial(context.Background(), app)
}

func checkOfficial(ctx context.Context, app string) (updateState, error) {
	s, err := checkMacInstallation(ctx, app)
	if err != nil {
		return s, err
	}
	s.setLatestMacRelease(scienceVersion)
	archive, _ := macArchiveCandidate()
	s.ChannelAvailable = archive == ""
	return s, nil
}

func (s *updateState) setLatestMacRelease(version string) {
	s.Latest = version
	cmp, err := compareVersions(version, s.Installed.Version)
	s.Available = s.DetectedPath == "" || (err == nil && cmp > 0 && s.Installed.Official)
}

func downloadApp(ctx context.Context, r officialRelease, dir string, report installReport) (string, error) {
	if !trustedAsset(r.URL) {
		return "", errors.New("更新地址无效")
	}
	report = report.advancing()
	archive := filepath.Join(dir, "release.zip")
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	copyErr := stageMacArchive(ctx, r, &installWriter{ctx: ctx, dest: f, report: report, total: officialArchiveSize}, report)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", fmt.Errorf("无法保存官方安装包：%w", closeErr)
	}
	report.send(82, "正在解压官方安装包")
	if err := validateArchive(archive); err != nil {
		return "", err
	}
	if err := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", archive, dir).Run(); err != nil {
		return "", errors.New("无法解压官方安装包")
	}
	report.send(90, "正在校验应用签名")
	candidate := filepath.Join(dir, "Claude Science.app")
	id, err := identifyApp(candidate)
	if err != nil || !id.Official || id.Version != r.Version || r.URL == officialArchiveURL && id != pinnedSource() {
		return "", errors.New("下载的应用与官方签名或发布版本不匹配")
	}
	return candidate, nil
}
func validateArchive(file string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	var total uint64
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") {
			return errors.New("安装包包含异常路径")
		}
		if name != "Claude Science.app" && !strings.HasPrefix(name, "Claude Science.app/") && name != "__MACOSX" && !strings.HasPrefix(name, "__MACOSX/") {
			return errors.New("安装包顶层目录无效")
		}
		if f.UncompressedSize64 > 8<<30-total {
			return errors.New("解压大小超过限制")
		}
		total += f.UncompressedSize64
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			b, err := io.ReadAll(io.LimitReader(rc, 4097))
			rc.Close()
			target := string(b)
			resolved := path.Join(path.Dir(name), target)
			if err != nil || len(b) > 4096 || path.IsAbs(target) || !strings.HasPrefix(resolved, "Claude Science.app/") {
				return errors.New("安装包包含异常链接")
			}
		}
	}
	return nil
}

func backupRoot(app string) string {
	return filepath.Join(filepath.Dir(app), ".cs-manager-backups")
}

func checkBackupRoot(root string) error {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return errors.New("备份目录所有者或权限异常")
	}
	return nil
}

func withUpdateLock(app string, work func(string) error) error {
	root := backupRoot(app)
	if err := os.Mkdir(root, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err := checkBackupRoot(root); err != nil {
		return err
	}
	d, err := os.Open(root)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := unix.Flock(int(d.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.New("另一项更新或恢复正在进行")
	}
	return work(root)
}
func swapApps(app, other string, current, desired appIdentity) error {
	a, e1 := identifyApp(app)
	b, e2 := identifyApp(other)
	if e1 != nil || e2 != nil || a != current || b != desired {
		return errors.New("安装或备份在操作前发生变化")
	}
	if err := requireStopped(app); err != nil {
		return err
	}
	if err := unix.RenameatxNp(unix.AT_FDCWD, app, unix.AT_FDCWD, other, unix.RENAME_SWAP); err != nil {
		return err
	}
	actual, err := identifyApp(app)
	if err != nil || actual != desired {
		return errors.New("应用已交换，重新核验失败。原安装仍在备份目录")
	}
	return nil
}
func installOfficial(ctx context.Context, app, expected string) (string, error) {
	return installMacRelease(ctx, app, expected, false)
}

func installMacRelease(ctx context.Context, app, expected string, onlyIfMissing bool) (string, error) {
	return installMacPinned(ctx, app, expected, onlyIfMissing, nil, nil)
}

func installPinned(ctx context.Context, app string, before updateState, progress func(int, string)) (string, error) {
	report := installReport(progress)
	report.send(2, "正在检查本机安装")
	_, err := installMacPinned(ctx, app, scienceVersion, before.DetectedPath == "", &before.Installed, report)
	if err != nil {
		return "", err
	}
	id, err := identifyApp(app)
	if err != nil || id != pinnedSource() {
		return "", errors.New("安装完成后无法确认官方应用签名与版本")
	}
	report.send(100, installSucceeded)
	return "", nil
}

func installMacPinned(ctx context.Context, app, expected string, onlyIfMissing bool, observed *appIdentity, report installReport) (string, error) {
	if expected != scienceVersion && !(onlyIfMissing && expected == "") {
		return "", errors.New("仅支持官方 Claude Science " + scienceVersion)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var backup string
	err := requireStopped(app)
	if err != nil {
		return "", err
	}
	err = withUpdateLock(app, func(root string) error {
		_, statErr := os.Lstat(app)
		missing := errors.Is(statErr, os.ErrNotExist)
		if statErr != nil && !missing {
			return statErr
		}
		if onlyIfMissing && !missing {
			return nil // The launch path verifies the app now present before use.
		}
		var before appIdentity
		var err error
		if !missing {
			before, err = identifyApp(app)
			if err != nil {
				return err
			}
		}
		if observed != nil && before != *observed {
			return errors.New("本机安装已变化，请重新检测版本")
		}
		if !missing && !before.Official {
			return errors.New("未确认官方签名，已停止替换应用")
		}
		r := officialRelease{Version: scienceVersion, URL: officialArchiveURL}
		cmp, compareErr := compareVersions(r.Version, before.Version)
		if !missing && (compareErr != nil || cmp <= 0) {
			return errors.New("已是当前版本或更高版本")
		}
		dir, err := os.MkdirTemp(root, time.Now().UTC().Format("20060102T150405.000000000Z")+"-")
		if err != nil {
			return err
		}
		retain := false
		defer func() {
			if !retain {
				os.RemoveAll(dir)
			}
		}()
		report.send(10, "正在准备官方安装包")
		candidate, err := downloadApp(ctx, r, dir, report)
		if err != nil {
			return err
		}
		report.send(95, "正在安装 Claude Science")
		after, err := identifyApp(candidate)
		if err != nil || !after.Official || after.Version != r.Version || r.URL == officialArchiveURL && after != pinnedSource() {
			return errors.New("安装前重新验证官方签名或发布版本失败")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(dir, "release.zip")); err != nil {
			return err
		}
		if missing {
			if err := requireStopped(app); err != nil {
				return err
			}
			return unix.RenameatxNp(unix.AT_FDCWD, candidate, unix.AT_FDCWD, app, unix.RENAME_EXCL)
		}
		raw, _ := json.Marshal(exchangeReceipt{Before: before, After: after, Target: app})
		if err := os.WriteFile(filepath.Join(dir, "receipt.json"), raw, 0600); err != nil {
			return err
		}
		retain = true
		backup = candidate
		return swapApps(app, candidate, before, after)
	})
	return backup, err
}

// Discovery only reads receipts. Restoring also verifies the actual app under
// the update lock and skips damaged copies before swapApps checks both again.
func matchingBackup(root, app string, current appIdentity, verify bool) (string, appIdentity, error) {
	if err := checkBackupRoot(root); err != nil {
		return "", appIdentity{}, err
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return "", appIdentity{}, err
	}
	for _, entry := range slices.Backward(dirs) {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		file := filepath.Join(dir, "receipt.json")
		if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			continue
		}
		b, err := os.ReadFile(file)
		var r exchangeReceipt
		if err != nil || json.Unmarshal(b, &r) != nil || r.After != current || r.Before.CDHash == "" || !releaseNumber.MatchString(r.Before.Version) {
			continue
		}
		// Legacy receipts were only issued for the canonical filename.
		if r.Target != "" && r.Target != app || r.Target == "" && filepath.Base(app) != "Claude Science.app" {
			continue
		}
		saved := filepath.Join(dir, "Claude Science.app")
		if info, err := os.Lstat(saved); err != nil || !info.IsDir() {
			continue
		}
		if verify {
			if actual, err := identifyApp(saved); err != nil || actual != r.Before {
				continue
			}
		}
		return saved, r.Before, nil
	}
	return "", appIdentity{}, errors.New("没有与当前安装匹配的更新备份")
}

func restoreOfficial(app string) (string, error) {
	var version string
	err := requireStopped(app)
	if err != nil {
		return "", err
	}
	err = withUpdateLock(app, func(root string) error {
		current, err := identifyApp(app)
		if err != nil {
			return err
		}
		saved, before, err := matchingBackup(root, app, current, true)
		if err != nil {
			return err
		}
		version = before.Version
		return swapApps(app, saved, current, before)
	})
	return version, err
}

func installedPath() string {
	home, _ := os.UserHomeDir()
	paths := []string{"/Applications/Claude Science.app", filepath.Join(home, "Applications", "Claude Science.app")}
	for _, p := range paths {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			return p
		}
	}
	return paths[0]
}
func launchOriginal(app string) error {
	id, err := identifyApp(app)
	if err != nil {
		return err
	}
	if id != pinnedSource() {
		return errors.New("请先安装官方 Claude Science " + scienceVersion)
	}
	return exec.Command("/usr/bin/open", app).Run()
}
