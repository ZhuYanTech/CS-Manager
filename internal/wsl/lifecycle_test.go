package wsl

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const selected = `Research $(id); lab`

// distroRun models the wsl.exe argument boundary, including the selected user.
func distroRun(t *testing.T, command func(root bool, script string) ([]byte, error)) Run {
	t.Helper()
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if reflect.DeepEqual(args, []string{"--list", "--verbose"}) {
			return []byte(listing + "  " + selected + "      Stopped       2\n"), nil
		}
		prefix := []string{"--distribution", selected}
		root := len(args) == 8
		if root {
			prefix = append(prefix, "--user", "root")
		}
		prefix = append(prefix, "--exec", "/bin/sh", "-c")
		if len(args) != len(prefix)+1 || !reflect.DeepEqual(args[:len(prefix)], prefix) || strings.Contains(args[len(prefix)], selected) {
			t.Fatalf("invalid distro command %q", args)
		}
		return command(root, args[len(prefix)])
	}
}

func TestListAndRegistration(t *testing.T) {
	run := distroRun(t, func(bool, string) ([]byte, error) { t.Fatal("unexpected distro command"); return nil, nil })
	ctx := context.Background()
	names, err := List(ctx, run)
	if err != nil || !reflect.DeepEqual(names, []string{"科研 Ubuntu", "Debian  Work", selected}) {
		t.Fatalf("List = %q, %v", names, err)
	}
	for _, operation := range []func(context.Context, Run, string) error{func(ctx context.Context, run Run, name string) error { return Deploy(ctx, run, name, run) }, Stop} {
		for _, name := range []string{"", "--exec", "Old Linux", "docker-desktop", "absent"} {
			if operation(ctx, run, name) == nil {
				t.Fatalf("accepted %q", name)
			}
		}
	}
}

func TestDeployRetry(t *testing.T) {
	var packages, attempts int
	var installed bool
	run := distroRun(t, func(root bool, script string) ([]byte, error) {
		if root {
			if script != installPackages {
				t.Fatal("unexpected root command")
			}
			packages++
			return nil, nil
		}
		switch script {
		case ordinaryUser, aptDistro, noManagedCLI:
			return nil, nil
		case dependencies:
			if packages == 0 {
				return []byte("missing"), nil
			}
			return []byte("ready"), nil
		case probe:
			if installed {
				return []byte("claude-science 0.1.76"), nil
			}
			return nil, errors.New("missing CLI")
		case installCLI:
			attempts++
			if attempts == 1 {
				return nil, errors.New("download interrupted")
			}
			installed = true
			return nil, nil
		}
		t.Fatalf("unexpected command %q", script)
		return nil, nil
	})
	for i, wantSuccess := range []bool{false, true, true} {
		err := Deploy(context.Background(), run, selected, run)
		if (err == nil) != wantSuccess {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if packages != 1 || attempts != 2 {
		t.Fatalf("apt runs %d, installer runs %d", packages, attempts)
	}
}

func TestDeployFailures(t *testing.T) {
	for _, tc := range []struct{ name, failure, message string }{
		{"root user", ordinaryUser, "non-root default user"}, {"unsupported OS", aptDistro, "Debian or Ubuntu"},
		{"apt failed", installPackages, "apt"}, {"old bubblewrap after apt", dependencies, "bubblewrap >= 0.8"},
		{"invalid installed version", probe, "invalid version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rootRuns, installs int
			run := distroRun(t, func(root bool, script string) ([]byte, error) {
				if root {
					rootRuns++
					if script != installPackages {
						t.Fatal("unexpected root command")
					}
				}
				switch script {
				case dependencies:
					if tc.failure == installPackages || tc.failure == dependencies {
						return []byte("missing"), nil
					}
					return []byte("ready"), nil
				case probe:
					if installs == 0 {
						return nil, errors.New("missing")
					}
					return []byte("not a version"), nil
				case installCLI:
					installs++
				}
				if script == tc.failure {
					return nil, errors.New("failed")
				}
				return nil, nil
			})
			err := Deploy(context.Background(), run, selected, run)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v", err)
			}
			if (rootRuns == 1) != (tc.failure == installPackages || tc.failure == dependencies) || (installs == 1) != (tc.failure == probe) {
				t.Fatalf("root runs %d, installer runs %d", rootRuns, installs)
			}
		})
	}
}

func TestStopAndVerify(t *testing.T) {
	for _, after := range []string{`{"running":false}`, `{"running":true}`, `{}`} {
		calls := 0
		stopped := false
		run := distroRun(t, func(root bool, script string) ([]byte, error) {
			if root {
				t.Fatal("unexpected root command")
			}
			switch script {
			case status:
				if stopped {
					return []byte(after), nil
				}
				return []byte(`{"running":true}`), nil
			case pathSetup + `exec claude-science stop`:
				calls++
				stopped = true
				return nil, nil
			}
			t.Fatalf("unexpected command %q", script)
			return nil, nil
		})
		for range 2 {
			err := Stop(context.Background(), run, selected)
			if (err == nil) != (after == `{"running":false}`) {
				t.Fatalf("status %s: %v", after, err)
			}
		}
		if after == `{"running":false}` && calls != 1 {
			t.Fatalf("stop issued %d times", calls)
		}
	}
}

func TestDeployCanceledDuringProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := distroRun(t, func(root bool, script string) ([]byte, error) {
		switch script {
		case ordinaryUser, aptDistro, noManagedCLI:
			return nil, nil
		case dependencies:
			return []byte("ready"), nil
		case probe:
			cancel()
			return nil, errors.New("killed")
		}
		t.Fatal("deployment continued after cancellation")
		return nil, nil
	})
	if err := Deploy(ctx, run, selected, run); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestPinnedWSLUpgrade(t *testing.T) {
	for _, tc := range []struct {
		old, status        string
		wantUpload, wantOK bool
	}{
		{"0.1.75", `{"running":false}`, true, true},
		{"0.1.75", `{"running":true}`, false, false},
		{"0.1.75", `{}`, false, false},
		{"0.1.76", "", false, true},
		{"0.1.77", "", false, false},
		{"0.2.0", "", false, false},
		{"0.1.1-test", "", false, false},
		{"unexpected", "", false, false},
	} {
		uploaded := false
		run := distroRun(t, func(root bool, script string) ([]byte, error) {
			if root {
				t.Fatal("unexpected root install")
			}
			switch script {
			case ordinaryUser, aptDistro:
				return nil, nil
			case dependencies:
				return []byte("ready"), nil
			case probe:
				if uploaded {
					return []byte(supportedVersion), nil
				}
				return []byte(tc.old), nil
			case status:
				return []byte(tc.status), nil
			default:
				t.Fatal("unexpected command", script)
				return nil, nil
			}
		})
		upload := distroRun(t, func(root bool, script string) ([]byte, error) {
			if root || script != installCLI || strings.Contains(script, "curl") {
				t.Fatal("invalid transfer command")
			}
			uploaded = true
			return nil, nil
		})
		err := Deploy(t.Context(), run, selected, upload)
		if (err == nil) != tc.wantOK || uploaded != tc.wantUpload {
			t.Fatalf("%+v: uploaded=%t, err=%v", tc, uploaded, err)
		}
	}
}
