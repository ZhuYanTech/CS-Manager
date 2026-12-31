package macworkspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/ZhuYanTech/CS-Manager/internal/workspaceassets"
)

const pinnedPlistHash = "e3441df151fb61ac16a79f621f09e95d75d8bfd9dc843dd8d451a3401c049a63"
const pinnedASARHash = "247a181000f4d10f265c279b1625dc7b0197027684a5cd4691f556491374ae1f"

// Recognize old Manager receipts solely for status, shutdown and replacement.
var legacySource = science.Identity{Version: "0.1.75", CDHash: "4577e006d913fd7853a77fae688d4dcdd5f535b3", Official: true}

var (
	cdHashPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Older verified app bundles can be stopped and replaced. New builds carry only the CLI and web resources.
const firstBundleRevision = 4 // First CLI-only .bundle, still valid for stopping and migration.
const runtimeRevision = 12
const workspaceBundleName = "Claude Science Runtime.bundle"
const workspaceBundleID = "com.cretu.csmanager.science-runtime"

type buildReceipt struct {
	Provider  string           `json:"provider,omitempty"`
	Runtime   int              `json:"runtime_revision,omitempty"`
	Schema    int              `json:"schema"`
	Base      string           `json:"base"`
	Model     string           `json:"model"`
	Source    science.Identity `json:"source"`
	Candidate science.Identity `json:"candidate"`
	CLI       string           `json:"cli"`
	ASAR      string           `json:"asar,omitempty"`
}

func (layout Layout) CurrentDir() string {
	return filepath.Join(layout.builds, "current")
}

func bundlePath(layout Layout) string {
	return filepath.Join(layout.CurrentDir(), workspaceBundleName)
}

func installedWorkspace(layout Layout) (string, error) {
	current := bundlePath(layout)
	legacy := filepath.Join(filepath.Dir(current), "Claude Science.app")
	_, currentErr := os.Lstat(current)
	_, legacyErr := os.Lstat(legacy)
	switch {
	case currentErr == nil && errors.Is(legacyErr, os.ErrNotExist):
		return current, nil
	case legacyErr == nil && errors.Is(currentErr, os.ErrNotExist):
		return legacy, nil
	case !errors.Is(currentErr, os.ErrNotExist) || !errors.Is(legacyErr, os.ErrNotExist):
		return "", errors.New("无法确认当前工作区构建的归属")
	default:
		return "", os.ErrNotExist
	}
}

func identifyWorkspaceBundle(app string) (science.Identity, error) {
	invalid := errors.New("工作区运行组件签名或身份无效")
	id := science.Identity{Version: science.Version}
	resolved, err := filepath.EvalSymlinks(app)
	if err != nil || resolved != app || filepath.Base(app) != workspaceBundleName {
		return science.Identity{}, invalid
	}
	if err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", app).Run(); err != nil {
		return science.Identity{}, invalid
	}
	cli, err := science.BundledCLI(app)
	if err != nil {
		return science.Identity{}, err
	}
	if err := exec.Command("/usr/bin/codesign", "--verify", "--strict", "--architecture", "arm64", cli).Run(); err != nil {
		return science.Identity{}, invalid
	}
	out, err := exec.Command("/usr/bin/codesign", "-dvvv", app).CombinedOutput()
	if err != nil {
		return science.Identity{}, invalid
	}
	fields := make(map[string]string)
	for line := range strings.SplitSeq(string(out), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			fields[key] = value
		}
	}
	id.CDHash = fields["CDHash"]
	if fields["Identifier"] != workspaceBundleID || fields["Format"] != "bundle" || fields["Signature"] != "adhoc" || !cdHashPattern.MatchString(id.CDHash) {
		return science.Identity{}, invalid
	}
	return id, nil
}

func checkSourceAsync(app string) <-chan error {
	checked := make(chan error, 1)
	go func() {
		_, err := verifySource(app)
		checked <- err
	}()
	return checked
}

func verifySource(app string) (science.Identity, error) {
	id, err := science.IdentifyApp(app)
	if err != nil || id != science.PinnedSource() {
		return science.Identity{}, errors.New("需要经过验签且指纹匹配的官方 macOS arm64 " + science.Version + " 原包")
	}
	cli, err := appFileHash(filepath.Join(app, "Contents/Resources/bin/claude-science"))
	if err != nil || cli != workspaceassets.CLIHash {
		return science.Identity{}, errors.New("官方 CLI 指纹与补丁不匹配")
	}
	asar, err := appFileHash(filepath.Join(app, "Contents/Resources/app.asar"))
	if err != nil || asar != pinnedASARHash {
		return science.Identity{}, errors.New("官方 ASAR 指纹与补丁不匹配")
	}
	plist, err := appFileHash(filepath.Join(app, "Contents/Info.plist"))
	if err != nil || plist != pinnedPlistHash {
		return science.Identity{}, errors.New("官方应用版本信息指纹不匹配")
	}
	return id, nil
}

func appFileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func receiptPath(app string) string {
	return filepath.Join(filepath.Dir(app), "manager-receipt.json")
}

func readBuildReceipt(app string) (buildReceipt, error) {
	var receipt buildReceipt
	b, err := ensureOwnedFile(receiptPath(app), 16<<10)
	if err != nil || json.Unmarshal(b, &receipt) != nil || receipt.Schema != 1 ||
		(receipt.Source != science.PinnedSource() && receipt.Source != legacySource) {
		return buildReceipt{}, errors.New("构建凭据无效")
	}
	canonicalBase, baseErr := Origin(receipt.Base)
	if receipt.Provider != "" && (receipt.Runtime < 9 || receipt.Base != ManagedOrigin || !sha256Pattern.MatchString(receipt.Provider)) || baseErr != nil || canonicalBase != receipt.Base || !localmodel.ValidWorkspaceID(receipt.Model) ||
		receipt.Candidate.Version != receipt.Source.Version || receipt.Candidate.Official ||
		!cdHashPattern.MatchString(receipt.Candidate.CDHash) ||
		!sha256Pattern.MatchString(receipt.CLI) ||
		receipt.Runtime < 0 || receipt.Runtime > runtimeRevision ||
		(receipt.Runtime >= firstBundleRevision && (receipt.ASAR != "" || receipt.Source != science.PinnedSource() || filepath.Base(app) != workspaceBundleName)) ||
		(receipt.Runtime < firstBundleRevision && (!sha256Pattern.MatchString(receipt.ASAR) || filepath.Base(app) != "Claude Science.app")) {
		return buildReceipt{}, errors.New("构建凭据字段无效")
	}
	return receipt, nil
}

func verifyWorkspaceBuild(app, home string, receipt buildReceipt) error {
	var id science.Identity
	var err error
	if receipt.Runtime >= firstBundleRevision {
		id, err = identifyWorkspaceBundle(app)
	} else {
		id, err = science.IdentifyApp(app)
	}
	if err != nil || id != receipt.Candidate {
		return errors.New("工作区与构建凭据中的本地签名版本不匹配")
	}
	cli, err := appFileHash(filepath.Join(app, "Contents/Resources/bin/claude-science"))
	if err != nil || cli != receipt.CLI {
		return errors.New("CLI 指纹与构建凭据不匹配")
	}
	if receipt.ASAR != "" {
		asar, err := appFileHash(filepath.Join(app, "Contents/Resources/app.asar"))
		if err != nil || asar != receipt.ASAR {
			return errors.New("旧工作区资源指纹与构建凭据不匹配")
		}
	}
	var config workspaceConfig
	manifest, err := os.ReadFile(filepath.Join(app, "Contents/Resources/local-instance.json"))
	if err != nil || json.Unmarshal(manifest, &config) != nil || config.Provider != receipt.Provider || config.Schema != 1 || config.BaseURL != receipt.Base || config.Model != receipt.Model || config.CLISHA256 != cli || config.ManagerHome != home {
		return errors.New("本地 API 设置或隔离目录校验失败")
	}
	return nil
}

func (r buildReceipt) matchesWorkspace(p Prefs, source science.Identity) bool {
	return r.Runtime == runtimeRevision && r.Provider == p.Provider && r.Base == p.Base && r.Model == p.Model && r.Source == source
}

func verifiedWorkspace(layout Layout) (string, buildReceipt, error) {
	app, err := installedWorkspace(layout)
	if err != nil {
		return "", buildReceipt{}, err
	}
	receipt, err := readBuildReceipt(app)
	if err == nil {
		err = verifyWorkspaceBuild(app, layout.Home, receipt)
	}
	return app, receipt, err
}
