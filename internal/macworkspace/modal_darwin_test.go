package macworkspace

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/ZhuYanTech/CS-Manager/resources/workspace"
)

// Run the official Python helper up to, but never past, its credential read.
// Only the temporary copy branches to the probe after native sandbox setup.
func TestManagerModalSandbox(t *testing.T) {
	env := os.Getenv("CS_TEST_MODAL_ENV")
	if env == "" {
		t.Skip("set CS_TEST_MODAL_ENV to a provisioned compute-provider-modal directory")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	source := science.InstalledPath()
	if _, err := verifySource(source); err != nil {
		t.Fatal(err)
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	// A sibling of the private home must also be inaccessible. Use the same
	// parent as a normal installation, without touching any existing workspace.
	support, err := os.MkdirTemp(filepath.Join(account.HomeDir, "Library/Application Support"), "sb")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(support)
	root := filepath.Join(support, workspaceDirName)
	layout := Layout{support: support, root: root, Home: filepath.Join(root, "home"), builds: filepath.Join(root, "builds")}
	if err := PrepareHome(layout); err != nil {
		t.Fatal(err)
	}
	envs := filepath.Join(layout.Home, ".claude-science/conda/envs")
	if err := os.MkdirAll(envs, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "/bin/cp", "-cR", env, filepath.Join(envs, "compute-provider-modal")).CombinedOutput(); err != nil {
		t.Fatalf("clone test environment: %v %s", err, out)
	}
	app := filepath.Join(layout.builds, workspaceBundleName)
	digest, err := writeWorkspacePayload(ctx, source, app)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := science.BundledCLI(app)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := os.ReadFile("../../tests/modal_sandbox.cjs")
	if err != nil {
		t.Fatal(err)
	}
	loader := filepath.Join(app, "Contents/Resources/release-bootstrap.cjs")
	if err := os.WriteFile(loader, append(bytes.Clone(workspace.Bootstrap), probe...), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = sealWorkspace(ctx, app, workspaceConfig{Schema: 1, BaseURL: ManagedOrigin, Model: "fixture", ManagerHome: layout.Home, CLISHA256: digest})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := workspaceCommand(ctx, cli, layout.Home, "serve", "--no-browser", "--host", "127.0.0.1", "--port", "0", "--sandbox-port", "0")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("Modal sandbox checks passed")) {
		t.Fatalf("sandbox check: %v\n%s", err, out[max(0, len(out)-3000):])
	}
}
