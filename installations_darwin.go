package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type macBuild struct {
	path string
	id   appIdentity
}
type macLauncher struct {
	workspaces     map[string]*mygo.Window
	launch         *launchProgress
	draft, saved   workspacePrefs
	workspace      workspaceState
	catalogModels  []string
	catalogElapsed time.Duration
	feedArchived   bool
	activeChoice   modelPrefs
	bridge         *modelBridge
	catalogBase    string
	workspaceMode  int
	modelKey       sessionKey
	builds         []macBuild
	defaultApp     string
	extraApps      []string
	feedPending    bool
	feedErr        error
	feedGeneration uint64
	otherRunning   string
	probing        bool
	generation     uint64
}

type workspacePrefs struct {
	Base, Model, Source string
	Provider            string `json:",omitempty"`
}

type workspaceState struct {
	Configured, Running, Unknown bool
	Model                        string
}

var listMacApps = mygo.Shell.InstalledApps

func installedBuilds(apps []mygo.InstalledApp, extra []string, inspect func(string) (appIdentity, error)) []macBuild {
	var paths []string
	for _, app := range apps {
		if app.ID != "com.anthropic.claudescience" || strings.Contains(app.Path, "/.") || strings.Contains(app.Path, ".app/") {
			continue
		}
		paths = append(paths, app.Path)
	}
	paths = append(paths, extra...)
	slices.Sort(paths)
	var builds []macBuild
	for _, path := range slices.Compact(paths) {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".app") {
			continue
		}
		if id, err := inspect(path); err == nil && id.Official {
			builds = append(builds, macBuild{path, id})
		}
	}
	slices.SortStableFunc(builds, func(a, b macBuild) int { cmp, _ := compareVersions(b.id.Version, a.id.Version); return cmp })
	return builds
}

func buildIndex(builds []macBuild, path string) int {
	return slices.IndexFunc(builds, func(b macBuild) bool { return b.path == path })
}
func (w *window) selectedBuild() int { return buildIndex(w.builds, w.path) }
func (w *window) selectSource() {
	w.draft.Source = w.path
	if w.path == w.defaultApp {
		w.draft.Source = ""
	}
}
func (w *window) buildLabels() []string {
	labels := make([]string, len(w.builds))
	for i, b := range w.builds {
		labels[i] = b.id.Version
		if slices.ContainsFunc(w.builds, func(v macBuild) bool { return v.id.Version == b.id.Version && v.path != b.path }) {
			labels[i] += fmt.Sprintf("  ·  %d", i+1)
		}
	}
	return labels
}

type macScan struct {
	defaultApp string
	builds     []macBuild
	path       string
	state      updateState
	other      string
}

func otherActiveBuild(builds []macBuild, selected, processes string) string {
	for _, b := range builds {
		if b.path == selected {
			continue
		}
		if running, _ := processesAt(b.path, processes); running {
			return b.path
		}
	}
	return ""
}
func scanMac(ctx context.Context, preferred string, extra []string) (macScan, error) {
	apps, err := listMacApps()
	if err != nil {
		return macScan{}, errors.New("无法扫描应用目录，请重试或手动选择应用")
	}
	fallback := managerInitialPath()
	result := macScan{defaultApp: fallback, builds: installedBuilds(apps, append(slices.Clone(extra), fallback), identifyApp), path: fallback}
	if len(result.builds) > 0 {
		result.path = result.builds[0].path
		if buildIndex(result.builds, preferred) >= 0 {
			result.path = preferred
		}
	}
	if len(result.builds) > 1 {
		if list, e := macProcessList(); e == nil {
			if preferred == "" {
				if active := otherActiveBuild(result.builds, "", list); active != "" {
					result.path = active
				}
			}
			result.other = otherActiveBuild(result.builds, result.path, list)
		}
	}
	if i := buildIndex(result.builds, result.path); i >= 0 {
		result.state, err = inspectMacInstallation(ctx, result.path, result.builds[i].id)
	} else {
		result.state, err = checkMacInstallation(ctx, result.path)
	}
	return result, err
}
func (w *window) applyScan(scan macScan) {
	w.generation++
	w.path, w.builds, w.otherRunning, w.defaultApp = scan.path, scan.builds, scan.other, scan.defaultApp
	w.state = scan.state
	w.ready = true
	if w.workspaceMode == localWorkspaceMode && w.state.Installed.Official {
		w.selectSource()
	}
}
func (w *window) scanInstallations(preferred string) {
	extra := slices.Clone(w.extraApps)
	switching := preferred != w.path
	w.job(&w.homeTask, reading, "正在检测已安装的 Claude Science…", func() (func(), error) {
		scan, err := scanMac(context.Background(), preferred, extra)
		return func() {
			latest := w.state.Latest
			if scan.path != "" {
				w.applyScan(scan)
			}
			// Selecting another build compares against the same feed. A
			// manual "检查版本" still fetches a new release snapshot.
			if switching && latest != "" {
				w.state.setLatestMacRelease(latest)
			} else {
				w.checkLatestOnOpen()
			}
			w.probeLauncher()
		}, err
	})
}
func (w *window) checkLatestOnOpen() {
	w.feedGeneration++
	seq := w.feedGeneration
	w.feedPending, w.feedErr = true, nil
	win := w.win
	go func() {
		r, err := latestRelease(context.Background())
		win.Update(func() {
			if seq != w.feedGeneration {
				return
			}
			w.feedPending, w.feedErr = false, err
			if err == nil {
				w.feedArchived = r.fromArchive
				w.state.setLatestMacRelease(r.Version)
			}
		})
	}()
}

func (w *window) changeMacInstall(action string) {
	path, latest, before, extra := w.path, w.state.Latest, w.state.Installed, slices.Clone(w.extraApps)
	w.job(&w.homeTask, changing, "正在校验并安装 Claude Science…", func() (func(), error) {
		ctx := context.Background()
		var err error
		if before.Version != "" {
			if actual, e := identifyApp(path); e != nil || actual != before {
				return nil, errors.New("所选安装已变化，请重新检测版本")
			}
		}
		switch {
		case action == "restore":
			_, err = restoreOfficial(path)
		case before.Version == "":
			_, err = installMacRelease(ctx, path, latest, true)
		default:
			_, err = installOfficial(ctx, path, latest)
		}
		scan, check := scanMac(ctx, path, extra)
		return func() {
			if scan.path != "" {
				w.applyScan(scan)
			}
			if err == nil && check == nil {
				w.homeTask.notice = "已安装 Claude Science " + w.state.Installed.Version
				if action == "restore" {
					w.homeTask.notice = "已恢复 Claude Science " + w.state.Installed.Version
				}
			}
			w.checkLatestOnOpen()
			w.probeLauncher()
		}, cmp.Or(err, check)
	})
}

// The caller verifies the selected bundle and its signature before launch.
func launchMacDesktop(ctx context.Context, app string) error {
	if _, running, err := macProcessState(app); err != nil || running {
		return errors.New("APP 已启动或无法确认进程状态")
	}
	if err := mygo.Shell.LaunchApp(mygo.InstalledApp{ID: "com.anthropic.claudescience", Path: app}); err != nil {
		return errors.New("无法打开所选 Claude Science 应用")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for {
		if _, running, _ := macProcessState(app); running {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("未检测到所选 APP 进程，请检查应用是否正常启动")
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (w *window) buildBlock() string {
	if w.state.DetectedPath == "" {
		return "请先安装 Claude Science，或选择已有应用"
	}
	if !w.state.Installed.Official {
		return "请选择通过官方签名校验的应用"
	}
	if w.workspaceMode == localWorkspaceMode {
		if w.state.Installed != pinnedSource() {
			return fmt.Sprintf("自定义模式需要官方 %s，请切换版本", pinnedVersion)
		}
	} else if w.otherRunning != "" {
		return "其他版本正在运行，请切换到该版本或先退出"
	}
	return ""
}
