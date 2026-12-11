package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

var needsRestart = errors.New("restart required")

const restartMessage = "请保存工作并重启 Windows，随后打开 CS Manager 自动继续部署。"

type setupSteps struct {
	save            func(string) error
	enable, install func(context.Context) error
	ready           func(context.Context) bool
	list            func(context.Context) ([]string, error)
	init, deploy    func(context.Context, string) error
	launch          func(string) error
}

func (ops setupSteps) run(ctx context.Context, stage, distro string, progress func(string)) (string, error) {
	if distro == "" {
		distro = defaultDistro
	}
	if err := ops.save(distro); err != nil {
		return "", err
	}
	if stage == "enable" {
		progress("请在 Windows 授权窗口确认启用 WSL。系统可能要求重启。")
		if err := ops.enable(ctx); err != nil {
			if errors.Is(err, needsRestart) {
				return restartMessage, nil
			}
			_ = ops.save("")
			return "", err
		}
		if !ops.ready(ctx) {
			return "WSL 启用请求已提交。请保存工作并重启 Windows，随后打开 CS Manager 继续部署。", nil
		}
	}
	names, err := ops.list(ctx)
	if !slices.Contains(names, distro) {
		if distro != defaultDistro {
			return "", fmt.Errorf("发行版 %s 当前不可用，请刷新或取消部署", distro)
		}
		if !ops.ready(ctx) {
			return "请重启 Windows，再打开 CS Manager 继续。", nil
		}
		progress("正在为当前 Windows 账户安装 Ubuntu 24.04…")
		if err := ops.install(ctx); err != nil {
			if errors.Is(err, needsRestart) {
				return restartMessage, nil
			}
			return "", err
		}
		names, err = ops.list(ctx)
		if err != nil || !slices.Contains(names, distro) {
			return "Ubuntu 尚未就绪。请重启后重新打开 CS Manager。", nil
		}
	}
	progress("正在准备 Linux 用户环境；首次运行请在 Ubuntu 窗口创建用户名和密码。")
	if distro == defaultDistro {
		if e := ops.init(ctx, distro); e != nil {
			return "", e
		}
	}
	progress("正在检查依赖并部署官方 Claude Science，完成后将打开浏览器…")
	if err := ops.deploy(ctx, distro); err != nil {
		return "", err
	}
	if err := ops.save(""); err != nil {
		return "", err
	}
	progress("安装已核验，正在启动 CS…")
	if err := ops.launch(distro); err != nil {
		return "", fmt.Errorf("CS 已安装；启动失败，可在界面重试：%w", err)
	}
	return "已打开 CS。请在浏览器中完成官方登录，然后选择项目开始使用。", nil
}
