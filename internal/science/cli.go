package science

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/versions"
)

func installLatestMac(ctx context.Context, app string) error {
	s, err := CheckOfficial(ctx, app)
	if err != nil {
		return err
	}
	if !s.Available && s.Ready() {
		fmt.Println("已安装 Claude Science", s.Installed.Version)
		return nil
	}
	if !s.Available || !versions.Valid(s.Latest) {
		return errors.New("没有可安装的官方版本，请先运行 cs-manager check-update。")
	}
	if !s.ChannelAvailable {
		fmt.Println("使用本机已验证的 Claude Science 归档", s.Latest)
	}
	if _, err := InstallOfficial(ctx, app, s.Latest); err != nil {
		return err
	}
	fmt.Println("已安装 Claude Science", s.Latest)
	return nil
}

func RunCLI(args []string, buildVersion string) error {
	ctx := context.Background()
	p := InstalledPath()
	if len(args) > 0 && (args[0] == "launch" || args[0] == "launch-local" || args[0] == "start") {
		if runtime.GOOS == "windows" && len(args) == 2 {
			p = args[1]
		}
		state, err := LocalInstallState(p)
		if err != nil {
			return err
		}
		if !state.Ready() || (runtime.GOOS == "windows" && p != "" && state.DetectedPath != p) {
			return errors.New("仅支持 Claude Science " + Version + "，请先打开 CS Manager 确认安装或更新。")
		}
		if runtime.GOOS == "windows" {
			p = state.DetectedPath
		}
	}
	switch {
	case len(args) == 1 && args[0] == "--version":
		fmt.Println(strings.TrimSpace(buildVersion))
		return nil
	case len(args) == 1 && args[0] == "check-update":
		s, err := CheckOfficial(ctx, p)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(s)
	case len(args) == 1 && (args[0] == "launch-local" || (runtime.GOOS != "windows" && (args[0] == "start" || args[0] == "stop"))):
		return localInstanceAction(ctx, p, args[0])
	case runtime.GOOS == "darwin" && len(args) == 1 && args[0] == "install":
		return installLatestMac(ctx, p)
	case runtime.GOOS != "darwin" && len(args) == 1 && (args[0] == "install" || args[0] == "update"):
		msg, err := InstallOfficial(ctx, p, "")
		if runtime.GOOS == "windows" && msg != "" {
			fmt.Println(msg)
		}
		return err
	case len(args) == 2 && (args[0] == "install" || args[0] == "update"):
		_, err := InstallOfficial(ctx, p, args[1])
		return err
	case len(args) == 1 && args[0] == "restore":
		_, err := RestoreOfficial(p)
		return err
	case runtime.GOOS == "windows" && len(args) == 2 && args[0] == "launch":
		return LaunchOriginal(args[1])
	case len(args) == 1 && args[0] == "launch":
		return LaunchOriginal(p)
	default:
		updateArg := "[版本]"
		if runtime.GOOS == "darwin" {
			updateArg = "<版本>"
		}
		return fmt.Errorf("用法：cs-manager [--version | check-update | install [版本] | update %s | restore | launch | launch-local | start | stop]。全局 npm 安装请用 self-update 更新 CS Manager", updateArg)
	}
}
