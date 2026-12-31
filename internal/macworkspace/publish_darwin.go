package macworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
)

func archiveBuild(builds, candidateParent, prefix string) (string, error) {
	if filepath.Dir(candidateParent) != builds || filepath.Base(candidateParent) != "current" {
		return "", errors.New("构建路径不在隔离目录内")
	}
	info, err := os.Lstat(candidateParent)
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || int(stat.Uid) != os.Getuid() {
		return "", errors.New("构建目录身份无法确认，未移动")
	}
	destination, err := os.MkdirTemp(builds, prefix)
	if err != nil {
		return "", err
	}
	if err := os.Remove(destination); err != nil {
		return "", err
	}
	if err := os.Rename(candidateParent, destination); err != nil {
		return "", err
	}
	return destination, nil
}

// Use the exact installation selected by the launcher, even if the saved
// preference names an older version or leaves the default path implicit.
func Prepare(ctx context.Context, source string, p Prefs, progress func(string)) (string, Layout, error) {
	base, err := Origin(p.Base)
	if err != nil {
		return "", Layout{}, err
	}
	p.Base = base
	if !localmodel.ValidWorkspaceID(p.Model) {
		return "", Layout{}, errors.New("请选择 API 模型目录中的精确模型 ID")
	}
	layout, err := UserLayout()
	if err != nil {
		return "", Layout{}, err
	}
	if err := PrepareHome(layout); err != nil {
		return "", Layout{}, err
	}
	candidate := bundlePath(layout)
	candidateParent := filepath.Dir(candidate)
	if info, err := os.Lstat(candidateParent); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			return "", Layout{}, errors.New("当前构建目录类型或权限异常")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() {
			return "", Layout{}, errors.New("当前构建目录所有者异常")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", Layout{}, err
	}
	// Independent, read-only signature checks. Never start or replace a
	// workspace unless both the selected source and existing build are valid.
	checked := checkSourceAsync(source)
	existing, previousReceipt, err := verifiedWorkspace(layout)
	if sourceErr := <-checked; sourceErr != nil {
		return "", Layout{}, sourceErr
	}
	if err == nil {
		if previousReceipt.matchesWorkspace(p, science.PinnedSource()) {
			return existing, layout, nil
		}
		oldStatus, statusErr := inspectDaemon(ctx, existing, layout.Home)
		if statusErr != nil || oldStatus.Running {
			return "", Layout{}, errors.New("请先停止当前工作区，再准备新配置")
		}
		if desktop, desktopErr := legacyDesktopRunning(existing); desktopErr != nil || desktop {
			return "", Layout{}, errors.New("请先关闭以前打开的独立桌面窗口")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", Layout{}, err
	}
	lease, err := lockWorkspace(layout.Home)
	if err != nil {
		return "", Layout{}, err
	}
	defer lease.Close()
	stage, err := os.MkdirTemp(layout.builds, ".build-*")
	if err != nil {
		return "", Layout{}, err
	}
	defer os.RemoveAll(stage)
	output := filepath.Join(stage, workspaceBundleName)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	receipt, err := buildWorkspace(ctx, source, output, layout.Home, p, progress)
	if err != nil {
		return "", Layout{}, err
	}
	b, _ := json.Marshal(receipt)
	if err := os.WriteFile(receiptPath(output), append(b, '\n'), 0600); err != nil {
		return "", Layout{}, err
	}
	if err := ensurePrivateDir(layout.builds); err != nil {
		return "", Layout{}, err
	}
	var previous string
	if existing != "" {
		if err := bindLegacyModel(layout.Home, previousReceipt); err != nil {
			return "", Layout{}, err
		}
		previous, err = archiveBuild(layout.builds, candidateParent, ".previous-*")
		if err != nil {
			return "", Layout{}, err
		}
	}
	if err := os.Rename(stage, candidateParent); err != nil {
		if previous != "" {
			if _, statErr := os.Lstat(candidateParent); errors.Is(statErr, os.ErrNotExist) {
				if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
					return "", Layout{}, fmt.Errorf("新构建发布失败；旧工作区保存在隔离目录 %s：%w", filepath.Base(previous), err)
				}
			}
		}
		return "", Layout{}, err
	}
	if app, published, err := verifiedWorkspace(layout); err != nil || app != candidate || published != receipt {
		if err == nil {
			err = errors.New("构建凭据在发布期间发生变化")
		}
		rejected, quarantineErr := archiveBuild(layout.builds, candidateParent, ".rejected-*")
		if quarantineErr != nil {
			return "", Layout{}, fmt.Errorf("新构建校验失败，产物仍留在 current；隔离失败：%w", err)
		}
		if previous == "" {
			return "", Layout{}, fmt.Errorf("新构建校验失败；未验证产物保存在隔离目录 %s：%w", filepath.Base(rejected), err)
		}
		if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
			return "", Layout{}, fmt.Errorf("新构建校验失败；旧工作区位于 %s，新产物位于 %s：%w", filepath.Base(previous), filepath.Base(rejected), err)
		}
		return "", Layout{}, fmt.Errorf("新构建校验失败；旧工作区已恢复，新产物保存在 %s：%w", filepath.Base(rejected), err)
	}
	return candidate, layout, nil
}
