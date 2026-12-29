package main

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
func prepareWorkspace(ctx context.Context, source string, p workspacePrefs, progress func(string)) (string, workspaceLayout, error) {
	base, err := workspaceOrigin(p.Base)
	if err != nil {
		return "", workspaceLayout{}, err
	}
	p.Base = base
	if !localmodel.ValidWorkspaceID(p.Model) {
		return "", workspaceLayout{}, errors.New("请选择 API 模型目录中的精确模型 ID")
	}
	layout, err := userWorkspace()
	if err != nil {
		return "", workspaceLayout{}, err
	}
	if err := prepareWorkspaceHome(layout); err != nil {
		return "", workspaceLayout{}, err
	}
	candidate := bundlePath(layout)
	candidateParent := filepath.Dir(candidate)
	if info, err := os.Lstat(candidateParent); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			return "", workspaceLayout{}, errors.New("当前构建目录类型或权限异常")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() {
			return "", workspaceLayout{}, errors.New("当前构建目录所有者异常")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", workspaceLayout{}, err
	}
	// Independent, read-only signature checks. Never start or replace a
	// workspace unless both the selected source and existing build are valid.
	checked := checkSourceAsync(source)
	existing, previousReceipt, err := verifiedWorkspace(layout)
	if sourceErr := <-checked; sourceErr != nil {
		return "", workspaceLayout{}, sourceErr
	}
	if err == nil {
		if previousReceipt.matchesWorkspace(p, pinnedSource()) {
			return existing, layout, nil
		}
		oldStatus, statusErr := inspectDaemon(ctx, existing, layout.home)
		if statusErr != nil || oldStatus.Running {
			return "", workspaceLayout{}, errors.New("请先停止当前工作区，再准备新配置")
		}
		if desktop, desktopErr := legacyDesktopRunning(existing); desktopErr != nil || desktop {
			return "", workspaceLayout{}, errors.New("请先关闭以前打开的独立桌面窗口")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", workspaceLayout{}, err
	}
	lease, err := lockWorkspace(layout.home)
	if err != nil {
		return "", workspaceLayout{}, err
	}
	defer lease.Close()
	stage, err := os.MkdirTemp(layout.builds, ".build-*")
	if err != nil {
		return "", workspaceLayout{}, err
	}
	defer os.RemoveAll(stage)
	output := filepath.Join(stage, workspaceBundleName)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	receipt, err := buildWorkspace(ctx, source, output, layout.home, p, progress)
	if err != nil {
		return "", workspaceLayout{}, err
	}
	b, _ := json.Marshal(receipt)
	if err := os.WriteFile(receiptPath(output), append(b, '\n'), 0600); err != nil {
		return "", workspaceLayout{}, err
	}
	if err := ensurePrivateDir(layout.builds); err != nil {
		return "", workspaceLayout{}, err
	}
	var previous string
	if existing != "" {
		if err := bindLegacyModel(layout.home, previousReceipt); err != nil {
			return "", workspaceLayout{}, err
		}
		previous, err = archiveBuild(layout.builds, candidateParent, ".previous-*")
		if err != nil {
			return "", workspaceLayout{}, err
		}
	}
	if err := os.Rename(stage, candidateParent); err != nil {
		if previous != "" {
			if _, statErr := os.Lstat(candidateParent); errors.Is(statErr, os.ErrNotExist) {
				if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
					return "", workspaceLayout{}, fmt.Errorf("新构建发布失败；旧工作区保存在隔离目录 %s：%w", filepath.Base(previous), err)
				}
			}
		}
		return "", workspaceLayout{}, err
	}
	if app, published, err := verifiedWorkspace(layout); err != nil || app != candidate || published != receipt {
		if err == nil {
			err = errors.New("构建凭据在发布期间发生变化")
		}
		rejected, quarantineErr := archiveBuild(layout.builds, candidateParent, ".rejected-*")
		if quarantineErr != nil {
			return "", workspaceLayout{}, fmt.Errorf("新构建校验失败，产物仍留在 current；隔离失败：%w", err)
		}
		if previous == "" {
			return "", workspaceLayout{}, fmt.Errorf("新构建校验失败；未验证产物保存在隔离目录 %s：%w", filepath.Base(rejected), err)
		}
		if rollbackErr := os.Rename(previous, candidateParent); rollbackErr != nil {
			return "", workspaceLayout{}, fmt.Errorf("新构建校验失败；旧工作区位于 %s，新产物位于 %s：%w", filepath.Base(previous), filepath.Base(rejected), err)
		}
		return "", workspaceLayout{}, fmt.Errorf("新构建校验失败；旧工作区已恢复，新产物保存在 %s：%w", filepath.Base(rejected), err)
	}
	return candidate, layout, nil
}
