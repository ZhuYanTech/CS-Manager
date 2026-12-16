package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed VERSION
var buildVersion string

const npmPackage = "@cretu/cs-manager"

func npmCommand(ctx context.Context, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		node, _ := exec.LookPath("node.exe")
		npm := filepath.Join(filepath.Dir(node), "node_modules", "npm", "bin", "npm-cli.js")
		return exec.CommandContext(ctx, node, append([]string{npm}, args...)...)
	}
	if runtime.GOOS != "darwin" {
		return exec.CommandContext(ctx, "npm", args...)
	}
	path := os.Getenv("PATH") + ":/opt/homebrew/bin:/usr/local/bin"
	bin, err := exec.LookPath("npm")
	if err != nil {
		bin = "/opt/homebrew/bin/npm"
		if _, err := os.Stat(bin); err != nil {
			bin = "/usr/local/bin/npm"
		}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "PATH="+path)
	return cmd
}
func npmVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := npmCommand(ctx, "view", npmPackage+"@latest", "version", "--json", "--registry=https://registry.npmjs.org").Output()
	if err != nil {
		return "", errors.New("无法读取 npm 版本。请确认已安装 npm、网络可用且发布包已上线。")
	}
	var v string
	if json.Unmarshal(b, &v) != nil || !releaseNumber.MatchString(v) {
		return "", errors.New("npm 返回了无法识别的版本")
	}
	return v, nil
}
func upgradeManager(ctx context.Context, expected string) error {
	v, err := npmVersion(ctx)
	if err != nil {
		return err
	}
	cmp, err := compareVersions(v, strings.TrimSpace(buildVersion))
	if err != nil || v != expected || cmp <= 0 {
		return errors.New("没有匹配的新版本，请重新检查")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := npmCommand(ctx, "install", "--global", "--ignore-scripts", "--registry=https://registry.npmjs.org", npmPackage+"@"+v).Run(); err != nil {
		return errors.New("npm 安装失败，请检查全局安装目录的写入权限")
	}
	return nil
}

type modelPrefs struct{ Base, Model, Protocol string }
type escapePrefs struct{ Base, Model, Source string }

// Workspace state describes the verified candidate, independently of unsaved edits.
type workspaceState struct {
	Port       int
	Configured bool
	Running    bool
	Unknown    bool
	Model      string
}

const anthropicProtocol = "Anthropic Messages"
const openAIProtocol = "OpenAI Chat Completions"

func prefsFile() string {
	d, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	return filepath.Join(d, "CS Manager", "models.json")
}
func loadPrefs() modelPrefs {
	p := modelPrefs{Base: "http://127.0.0.1:3425"}
	b, err := os.ReadFile(prefsFile())
	if err == nil && len(b) < 4096 {
		var saved modelPrefs
		if json.Unmarshal(b, &saved) == nil && saved.Base != "" {
			p = saved
		}
	}
	if p.Protocol != openAIProtocol {
		p.Protocol = anthropicProtocol
	}
	return p
}
func savePrefs(p modelPrefs) error {
	file := prefsFile()
	if file == "" {
		return errors.New("无法定位设置目录")
	}
	d := filepath.Dir(file)
	if err := os.MkdirAll(d, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(d, ".models-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(p); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}
func cli(args []string) error {
	ctx := context.Background()
	p := installedPath()
	switch {
	case len(args) == 1 && args[0] == "--version":
		fmt.Println(strings.TrimSpace(buildVersion))
		return nil
	case len(args) == 1 && args[0] == "check-update":
		s, err := checkOfficial(ctx, p)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(s)
	case len(args) == 1 && (args[0] == "launch-local" || (runtime.GOOS != "windows" && (args[0] == "start" || args[0] == "stop"))):
		return localInstanceAction(ctx, p, args[0])
	case runtime.GOOS == "linux" && len(args) == 1 && (args[0] == "install" || args[0] == "update"):
		_, err := installOfficial(ctx, p, "")
		return err
	case len(args) == 2 && (args[0] == "install" || args[0] == "update"):
		_, err := installOfficial(ctx, p, args[1])
		return err
	case len(args) == 1 && args[0] == "restore":
		_, err := restoreOfficial(p)
		return err
	case runtime.GOOS == "windows" && len(args) == 2 && args[0] == "launch":
		return launchOriginal(args[1])
	case len(args) == 1 && args[0] == "launch":
		return launchOriginal(p)
	default:
		return errors.New("用法：cs-manager [--version | check-update | install 版本 | update 版本 | restore | launch | launch-local | start | stop]")
	}
}
