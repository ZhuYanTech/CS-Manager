package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

// The CLI loads these two modules itself. The browser receives the picker as
// part of the settings page. No other files are extracted from the manager.
//
//go:embed resources/workspace/release-bootstrap.cjs
var workspaceBootstrap []byte

//go:embed resources/workspace/local-runtime.cjs
var modelAdapter []byte

//go:embed resources/workspace/folder-picker.js
var folderPicker []byte

type workspaceConfig struct {
	Provider    string `json:"provider,omitempty"`
	Schema      int    `json:"schema"`
	BaseURL     string `json:"baseURL"`
	Model       string `json:"model"`
	CLISHA256   string `json:"cliSHA256"`
	ManagerHome string `json:"managerHome"`
}

const workspacePlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>` + workspaceBundleID + `</string>
<key>CFBundlePackageType</key><string>BNDL</string>
<key>CFBundleShortVersionString</key><string>` + pinnedVersion + `</string>
<key>CFBundleVersion</key><string>` + pinnedVersion + `</string>
</dict></plist>`

func buildWorkspace(ctx context.Context, source, output, home string, p workspacePrefs, progress func(string)) (buildReceipt, error) {
	var receipt buildReceipt
	progress("核对模型服务和所选模型")
	var models []string
	var err error
	if p.Provider != "" {
		if p.Base != managedOrigin || !sha256Pattern.MatchString(p.Provider) {
			return receipt, errors.New("模型来源配置无效")
		}
		models, err = localmodel.SocketCatalog(ctx, modelSocket(home, p.Provider))
	} else {
		models, err = (localmodel.APIKey{}).CustomCatalog(ctx, p.Base)
	}
	if err != nil {
		return receipt, fmt.Errorf("工作区模型目录检查失败：%w", err)
	}
	if !slices.Contains(models, p.Model) {
		return receipt, errors.New("所选模型不在此服务的目录中，请重新获取模型")
	}
	progress("构建工作区运行组件")
	digest, err := writeWorkspacePayload(ctx, source, output)
	if err != nil {
		return receipt, fmt.Errorf("构建本机工作区失败：%w", err)
	}
	config := workspaceConfig{Provider: p.Provider, Schema: 1, BaseURL: p.Base, Model: p.Model, ManagerHome: home, CLISHA256: digest}
	// Signing touches only the private copy. Re-check the original concurrently
	// and require both results before writing the build receipt.
	progress("签名并验证运行组件")
	checked := checkSourceAsync(source)
	identity, err := sealWorkspace(ctx, output, config)
	sourceErr := <-checked
	if err != nil {
		return receipt, err
	}
	if sourceErr != nil {
		return receipt, sourceErr
	}
	if err := ctx.Err(); err != nil {
		return receipt, err
	}
	return buildReceipt{Provider: p.Provider, Schema: 1, Runtime: runtimeRevision, Base: p.Base, Model: p.Model, Source: pinnedSource(), Candidate: identity, CLI: digest}, nil
}

func signWorkspacePart(ctx context.Context, path string, executable bool) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	args := []string{"--force", "--sign", "-", "--timestamp=none", "--preserve-metadata=identifier,entitlements"}
	if executable {
		args = append(args, "--options", "runtime")
	}
	if err := exec.CommandContext(ctx, "/usr/bin/codesign", append(args, path)...).Run(); err != nil {
		return fmt.Errorf("本地签名失败：%s", filepath.Base(path))
	}
	return nil
}

func writeWorkspacePayload(ctx context.Context, source, output string) (string, error) {
	cli, err := bundledCLI(source)
	if err != nil {
		return "", err
	}
	original, err := os.ReadFile(cli)
	if err != nil {
		return "", err
	}
	binary, web, err := workspaceassets.Build(original, folderPicker)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(output, 0700); err != nil {
		return "", err
	}
	resources := filepath.Join(output, "Contents/Resources")
	if err := os.MkdirAll(filepath.Join(resources, "bin"), 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(output, "Contents/Info.plist"), []byte(workspacePlist), 0600); err != nil {
		return "", err
	}
	for name, data := range map[string][]byte{"release-bootstrap.cjs": workspaceBootstrap, "local-runtime.cjs": modelAdapter} {
		if err := os.WriteFile(filepath.Join(resources, name), data, 0600); err != nil {
			return "", err
		}
	}
	if err := writeWebAssets(filepath.Join(resources, "local-web-dist"), web); err != nil {
		return "", err
	}
	path := filepath.Join(resources, "bin/claude-science")
	if err := os.WriteFile(path, binary, 0700); err != nil {
		return "", err
	}
	if err := signWorkspacePart(ctx, path, true); err != nil {
		return "", err
	}
	signed, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if err := workspaceassets.VerifySigned(binary, signed); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(signed)), nil
}

func writeWebAssets(dir string, web map[string][]byte) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, data := range web {
		if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		if err := root.WriteFile(name, data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func sealWorkspace(ctx context.Context, app string, config workspaceConfig) (appIdentity, error) {
	data, err := json.Marshal(config)
	if err != nil {
		return appIdentity{}, err
	}
	path := filepath.Join(app, "Contents/Resources/local-instance.json")
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return appIdentity{}, err
	}
	if err := signWorkspacePart(ctx, app, false); err != nil {
		return appIdentity{}, err
	}
	id, err := identifyWorkspaceBundle(app)
	if err != nil {
		return appIdentity{}, err
	}
	digest, err := appFileHash(filepath.Join(app, "Contents/Resources/bin/claude-science"))
	if err != nil || digest != config.CLISHA256 {
		return appIdentity{}, errors.New("签名后的工作区 CLI 指纹不匹配")
	}
	return id, nil
}
