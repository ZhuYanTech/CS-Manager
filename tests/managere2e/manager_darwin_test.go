package managere2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type manager struct {
	t                *testing.T
	ctx              context.Context
	repo, root, data string
	evidence         string
	downloadFixture  string
	provider         *provider
	app              *exec.Cmd
	done             chan struct{}
	main, page       int
}

func (m *manager) check(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

func (m *manager) require(ok bool, message string) {
	m.t.Helper()
	if !ok {
		m.t.Fatal(message)
	}
}

func (m *manager) build() string {
	app := filepath.Join(m.root, "CS Manager E2E.app")
	contents := filepath.Join(app, "Contents")
	exe := filepath.Join(contents, "MacOS/CS Manager")
	m.check(os.MkdirAll(filepath.Dir(exe), 0700))
	m.check(os.Mkdir(filepath.Join(contents, "Resources"), 0700))
	run := func(tool string, args ...string) {
		ctx, cancel := context.WithTimeout(m.ctx, 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Dir = m.repo
		cmd.Env = append(cmd.Environ(), "GOTOOLCHAIN=local", "CGO_ENABLED=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			m.t.Fatalf("%s failed: %v\n%s", tool, err, output)
		}
	}
	run("go", "build", "-tags", "e2e", "-trimpath", "-o", exe, ".")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(m.repo, name))
		m.check(err)
		return data
	}
	plist := filepath.Join(contents, "Info.plist")
	m.check(os.WriteFile(plist, read("resources/manager-Info.plist"), 0600))
	m.check(os.WriteFile(filepath.Join(contents, "Resources/icon.png"), read("resources/icon.png"), 0600))
	run("/usr/bin/plutil", "-replace", "CFBundleIdentifier", "-string", "com.cretu.csmanager.local-e2e", plist)
	run("/usr/bin/plutil", "-replace", "CFBundleShortVersionString", "-string", strings.TrimSpace(string(read("VERSION"))), plist)
	run("/usr/bin/codesign", "--force", "--sign", "-", app)
	run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
	return exe
}

type daemon struct {
	PID, Port int
	StartedAt string `json:"started_at"`
}

// The e2e build verifies the source, receipt, executable, listener and live
// generation. Cleanup must never signal a PID read from a lock file.
func (m *manager) control(op string) daemon {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.app.Path)
	cmd.Dir = m.root
	// The plugin listens during init, before main can select control mode.
	cmd.Env = append(m.app.Env, "MYGO_AUTOMATION=", "CS_MANAGER_E2E_CONTROL="+op)
	output, err := cmd.Output()
	if err != nil {
		m.t.Fatalf("Manager %s check failed: %v", op, err)
	}
	var result struct {
		daemon
		OK, Running   bool
		DataDir       string `json:"data_dir"`
		Boot          string
		Frames        *int `json:"active_frames"`
		Conversations *int `json:"active_conversations"`
	}
	m.check(json.Unmarshal(output, &result))
	if op == "status" {
		m.require(result.Running && result.PID > 1 && result.Port > 1 && result.Port <= 65535 &&
			result.StartedAt != "" && result.DataDir == m.data && result.Boot == "serving" &&
			result.Frames != nil && *result.Frames >= 0 && result.Conversations != nil && *result.Conversations >= 0,
			"expected the verified private workspace daemon")
	} else {
		m.require(result.OK, "Manager did not acknowledge "+op)
	}
	return result.daemon
}

func (m *manager) stopped() bool {
	_, err := os.Lstat(filepath.Join(m.data, "operon.lock"))
	return errors.Is(err, os.ErrNotExist)
}

func (m *manager) cleanup(owner *os.File) {
	// Closing the pipe prevents new starts and drains even a pre-lock child.
	// The runner's test context is already cancelled at this point.
	_ = owner.Close()
	select {
	case <-m.done:
	case <-time.After(20 * time.Second):
		_ = m.app.Process.Kill()
		<-m.done
	}
	if !m.app.ProcessState.Success() || !m.stopped() {
		m.t.Error("isolated Manager exited without completing teardown")
		m.control("stop")
	}
}

func (m *manager) removeRoot(original os.FileInfo) {
	if m.evidence != "" {
		if log, err := os.ReadFile(filepath.Join(m.root, "manager.log")); err == nil {
			if err := os.WriteFile(filepath.Join(m.evidence, "manager.log"), log, 0600); err != nil {
				m.t.Error(err)
			}
		}
	}
	info, err := os.Lstat(m.root)
	if err != nil || !info.IsDir() || !os.SameFile(original, info) {
		m.t.Error("isolated test directory changed, refusing removal")
		return
	}
	if m.app != nil && m.app.Process != nil {
		// The Manager may have exited unexpectedly. Check the actual process
		// table as well as the lock before removing its executable and data.
		out, err := exec.Command("/bin/ps", "-axww", "-o", "comm=").Output()
		if err != nil || strings.Contains(string(out), m.root+"/") || !m.stopped() {
			m.t.Errorf("cannot confirm test workspace stopped, retained %s", m.root)
			return
		}
		const register = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
		if err := exec.Command(register, "-u", filepath.Join(m.root, "CS Manager E2E.app")).Run(); err != nil {
			m.t.Errorf("unregistering test app: %v", err)
		}
	}
	if err := os.RemoveAll(m.root); err != nil {
		m.t.Error(err)
	}
}

func (m *manager) launch(mode string, inspect bool) {
	source := os.Getenv("CS_MANAGER_E2E_SOURCE")
	if mode == "install" {
		m.require(!inspect, "offline installation cannot inspect host applications")
		source = filepath.Join(m.root, "uninstalled", "Claude Science.app")
	}
	if source == "" {
		source = "/Applications/Claude Science.app"
	} else if !filepath.IsAbs(source) {
		source = filepath.Join(m.repo, source)
	}
	source, err := filepath.Abs(source)
	m.check(err)
	home, tmp := filepath.Join(m.root, "home"), filepath.Join(m.root, "tmp")
	m.check(os.Mkdir(home, 0700))
	m.check(os.Mkdir(tmp, 0700))
	socket := filepath.Join(m.root, "manager.sock")
	m.app = exec.Command(m.build())
	m.app.Dir = m.root
	m.app.Env = []string{
		"PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8",
		"HOME=" + home, "CFFIXED_USER_HOME=" + home, "TMPDIR=" + tmp, "MYGO_AUTOMATION=" + socket,
		"CS_MANAGER_E2E_ROOT=" + m.root, "CS_MANAGER_E2E_SOURCE=" + source,
	}
	if m.downloadFixture != "" {
		m.app.Env = append(m.app.Env, "CS_MANAGER_E2E_DOWNLOAD_URL="+m.downloadFixture)
	}
	if inspect {
		m.app.Env = append(m.app.Env, "CS_MANAGER_E2E_INSPECT_INSTALLED=1")
	}
	if mode == "install" {
		m.app.Env = append(m.app.Env, "CS_MANAGER_E2E_INSTALL=1")
	}
	if mode == "entries" {
		m.app.Env = append(m.app.Env, "CS_MANAGER_E2E_ENTRIES=1")
	}
	if mode == "compact" {
		m.app.Env = append(m.app.Env, "CS_MANAGER_E2E_COMPACT_DARK=1")
	}
	if mode == "full" || mode == "entries" {
		m.control("source")
	}
	log, err := os.OpenFile(filepath.Join(m.root, "manager.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	m.check(err)
	defer log.Close()
	m.app.Stdout, m.app.Stderr = log, log
	reader, owner, err := os.Pipe()
	m.check(err)
	defer reader.Close()
	m.app.ExtraFiles = []*os.File{reader}
	// Terminal interrupts go to the runner. It closes the owner pipe after
	// cancelling automation, without also killing Manager in mid-cleanup.
	m.app.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := m.app.Start(); err != nil {
		owner.Close()
		m.t.Fatal(err)
	}
	go func() {
		_ = m.app.Wait()
		close(m.done)
	}()
	m.t.Cleanup(func() { m.cleanup(owner) })
	m.wait("automation socket", 25*time.Second, func() bool {
		conn, err := net.DialTimeout("unix", socket, time.Second)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	})
	m.main = m.waitWindow("content", 20*time.Second).ID
}

func TestManagerE2E(t *testing.T) {
	mode := os.Getenv("CS_MANAGER_E2E")
	switch mode {
	case "":
		t.Skip("set CS_MANAGER_E2E=full, entries, catalog, compact, install or download to run the isolated macOS app")
	case "full", "entries", "catalog", "compact", "install", "download":
	default:
		t.Fatal("unknown CS_MANAGER_E2E mode")
	}
	oldMask := syscall.Umask(0077)
	t.Cleanup(func() { syscall.Umask(oldMask) })
	ctx, cancel := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	t.Cleanup(cancel)
	catalog := mode == "catalog" || mode == "compact"
	inspect := mode == "full" || mode == "entries" || os.Getenv("CS_MANAGER_E2E_INSPECT_INSTALLED") == "1"
	m := &manager{t: t, ctx: ctx, provider: &provider{}, done: make(chan struct{})}
	if mode != "install" {
		m.provider = startProvider(t, catalog)
	}
	repo, err := filepath.Abs("../..")
	m.check(err)
	m.repo, err = filepath.EvalSymlinks(repo)
	m.check(err)
	m.root, err = os.MkdirTemp("/private/tmp", "csm-e2e-")
	m.check(err)
	original, err := os.Lstat(m.root)
	m.check(err)
	t.Cleanup(func() { m.removeRoot(original) })
	m.data = filepath.Join(m.root, "support/escape-workspace/home/.claude-science")
	t.Log("Isolated test directory:", m.root)
	if os.Getenv("CS_MANAGER_E2E_KEEP_EVIDENCE") == "1" {
		m.evidence, err = os.MkdirTemp("/private/tmp", "csm-evidence-")
		m.check(err)
		fmt.Println("Private E2E evidence:", m.evidence)
	}
	if mode == "download" {
		m.testDownloads()
		return
	}
	if mode == "install" {
		m.writeReport(m.testOfflineInstall())
		return
	}
	m.launch(mode, inspect)
	report := m.launcher(inspect, mode == "compact")
	switch mode {
	case "entries":
		m.entries(report)
	case "full":
		m.workspace(report)
	default:
		m.catalog(report)
	}
	m.writeReport(report)
}

func (m *manager) writeReport(report map[string]any) {
	m.t.Helper()
	data, err := json.MarshalIndent(report, "", "  ")
	m.check(err)
	if m.evidence != "" {
		m.check(os.WriteFile(filepath.Join(m.evidence, "validation.json"), append(data, '\n'), 0600))
	}
	m.t.Logf("%s", data)
}
