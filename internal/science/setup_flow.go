package science

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

var needsRestart = errors.New("restart required")

const RestartMessage = "请保存工作并重启 Windows，随后打开 CS Manager 自动继续准备。"

// Phase boundaries are also used by the Windows preparation page. The archive
// reporter supplies the transfer and verification progress within the last step.
const (
	checkWSL     = 1
	CheckUbuntu  = 5
	CheckScience = 20
)

type setupSteps struct {
	save     func(string) error
	restart  func(string) error
	ready    func(context.Context) (bool, error)
	enable   func(context.Context) error
	list     func(context.Context) ([]string, error)
	install  func(context.Context, bool) error
	register func(context.Context) (bool, error)
	init     func(context.Context, string, bool) error
	deploy   func(context.Context, string) error
}

func (ops setupSteps) run(ctx context.Context, stage, distro string, progress InstallReport) (string, error) {
	if distro == "" {
		distro = DefaultDistro
	}
	if stage == "restart" {
		return RestartMessage, nil
	}
	progress.send(checkWSL, "正在检查 WSL2 和虚拟机平台")
	ready, err := ops.ready(ctx)
	if err != nil {
		return "", err
	}
	if !ready && stage != "enable" {
		return "", errors.New("WSL2 状态已变化，请重新检测后启用")
	}
	if err := ops.save(distro); err != nil {
		return "", err
	}
	pause := func() (string, error) {
		if err := ops.restart(distro); err != nil {
			return "", err
		}
		return RestartMessage, nil
	}
	if !ready {
		progress.send(2, "正在启用 WSL2，请确认 Windows 管理员授权")
		if err := ops.enable(ctx); err != nil {
			if errors.Is(err, needsRestart) {
				return pause()
			}
			return "", errors.Join(err, ops.save(""))
		}
		ready, err = ops.ready(ctx)
		if err != nil {
			return "", err
		}
		if !ready {
			return "", errors.New("WSL2 仍不可用，请确认虚拟化和虚拟机平台已启用，并检查 Windows 更新")
		}
	}

	progress.send(CheckUbuntu, "正在检查 WSL2 发行版")
	names, err := ops.list(ctx)
	if err != nil {
		return "", err
	}
	fresh := !slices.Contains(names, distro)
	if fresh {
		if distro != DefaultDistro {
			return "", fmt.Errorf("未找到 %s，请重新检测或取消准备后选择其他发行版", distro)
		}
		fresh, err = ops.installUbuntu(ctx, progress)
		if err != nil {
			if errors.Is(err, needsRestart) {
				return pause()
			}
			return "", err
		}
	}
	progress.send(12, "正在自动初始化并验证 Linux 普通用户")
	if err := ops.init(ctx, distro, fresh); err != nil {
		return "", err
	}
	progress.send(15, "正在检查并补齐 Linux 依赖")
	if err := ops.deploy(ctx, distro); err != nil {
		return "", err
	}
	if err := ops.save(""); err != nil {
		return "", err
	}
	return installSucceeded, nil
}

// A successful --no-launch can mean only that a Store package was installed.
// Wait for delayed registration and try the other source only if still absent.
func (ops setupSteps) installUbuntu(ctx context.Context, progress InstallReport) (bool, error) {
	var lastErr error
	for _, web := range []bool{false, true} {
		if web {
			progress.send(10, "正在改用网络直连安装 Ubuntu 24.04")
		} else {
			progress.send(6, "正在下载并安装 Ubuntu 24.04，可能需要几分钟")
		}
		lastErr = ops.install(ctx, web)
		if errors.Is(lastErr, needsRestart) || ctx.Err() != nil {
			return false, errors.Join(lastErr, ctx.Err())
		}
		progress.send(10, "正在确认当前 Windows 账户已注册 Ubuntu")
		// Recheck even on failure. Another installer may have completed.
		names, err := ops.list(ctx)
		if slices.Contains(names, DefaultDistro) && err == nil {
			return lastErr == nil, nil
		}
		// A previous install can leave just the signed Store package behind.
		// Recover that case even when --install reports "already installed".
		if err == nil {
			registered, regErr := ops.register(ctx)
			if errors.Is(regErr, needsRestart) || ctx.Err() != nil {
				return false, errors.Join(regErr, ctx.Err())
			}
			if regErr != nil {
				lastErr = regErr
			} else if registered {
				lastErr = nil
			} else if lastErr != nil {
				continue
			}
		} else if lastErr != nil {
			return false, errors.Join(lastErr, err)
		}
		if ok, err := waitForUbuntu(ctx, ops.list, 30*time.Second, time.Second); err != nil || ok {
			return ok, err
		}
	}
	if lastErr != nil {
		return false, lastErr
	}
	return false, errors.New("Ubuntu 注册尚未完成，请稍后重试。已下载的组件会保留")
}

func waitForUbuntu(ctx context.Context, list func(context.Context) ([]string, error), timeout, interval time.Duration) (bool, error) {
	wait, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		names, err := list(wait)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err == nil && slices.Contains(names, DefaultDistro) {
			return true, nil
		}
		select {
		case <-wait.Done():
			return false, errors.Join(ctx.Err(), err)
		case <-tick.C:
		}
	}
}
