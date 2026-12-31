package wsl

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestInitializeUbuntu(t *testing.T) {
	for _, tc := range []struct {
		label, distro, state                         string
		fresh, prior, create, setDefault, legacy, ok bool
	}{
		{"existing account", "Ubuntu-24.04", "ready", false, false, false, false, false, true},
		{"existing account on fresh image", "Ubuntu-24.04", "missing", true, false, false, false, false, true},
		{"registered before interruption", "Ubuntu-24.04", "user", false, false, true, false, false, true},
		{"existing root", "Ubuntu", "user", false, false, true, false, false, true},
		{"missing uid", "Ubuntu-22.04", "unavailable", false, false, true, false, false, true},
		{"already provisioned", "Ubuntu-24.04", "user", false, true, false, false, false, true},
		{"unsupported", "Ubuntu-24.04", "unsupported", true, false, false, false, false, false},
		{"non-Ubuntu", "Debian", "user", false, false, false, false, false, false},
		{"custom name", "Ubuntu-Work", "user", false, false, false, false, false, false},
		{"fresh", "Ubuntu-24.04", "user", true, false, true, true, false, true},
		{"fresh, no default uid", "Ubuntu-24.04", "unavailable", true, false, true, true, false, true},
		{"no default switch support", "Ubuntu-24.04", "user", true, false, true, true, true, true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			name := tc.distro
			created, configured, legacy := false, false, false
			run := func(ctx context.Context, args ...string) ([]byte, error) {
				switch {
				case slices.Equal(args, []string{"--list", "--verbose"}):
					return []byte("* " + name + "    Stopped    2\n"), nil
				case slices.Equal(args, []string{"--distribution", name, "--exec", "/bin/sh", "-c", inspect}):
					if configured && !tc.legacy {
						return []byte("missing"), nil
					}
					if tc.state == "unavailable" {
						return nil, errors.New("missing uid")
					}
					return []byte(tc.state), nil
				case slices.Equal(args, []string{"--distribution", name, "--user", "csmanager", "--exec", "/bin/sh", "-c", managedIdentity + inspect}):
					if created || tc.prior {
						return []byte("missing"), nil
					}
					return nil, errors.New("no managed account")
				case slices.Equal(args, []string{"--distribution", name, "--user", "root", "--exec", "/bin/sh", "-c", createUser}):
					if created || tc.prior {
						t.Fatal("recreating managed account on retry")
					}
					created = true
					return []byte("sole"), nil
				case slices.Equal(args, []string{"--manage", name, "--set-default-user", "csmanager"}):
					if !created {
						t.Fatal("changed user before creation")
					}
					configured = true
					if tc.legacy {
						return nil, errors.New("unsupported flag")
					}
				default:
					t.Fatal("unexpected command", args)
				}
				return nil, nil
			}
			err := Initialize(t.Context(), run, name, tc.fresh, func(context.Context) error { legacy = true; return errors.New("no launcher") })
			if (err == nil) != tc.ok || created != tc.create || configured != tc.setDefault || legacy != tc.legacy {
				t.Fatal(err, created, configured, legacy)
			}
			if tc.ok {
				if err = Initialize(t.Context(), run, name, false, nil); err != nil {
					t.Fatal(err)
				}
				acct, err := Runtime(t.Context(), run, name)
				wantExplicit := tc.prior || created && (!configured || tc.legacy)
				if err != nil || (acct.managedDistro == name) != wantExplicit {
					t.Fatal(acct, err)
				}
			}
		})
	}
}

func TestProvisionFailsClosed(t *testing.T) {
	const name = "Ubuntu-24.04"
	for _, conflict := range []bool{true, false} {
		run := func(_ context.Context, args ...string) ([]byte, error) {
			switch args[len(args)-1] {
			case "--verbose":
				return []byte("* " + name + "    Running    2"), nil
			case inspect:
				return []byte("user"), nil
			case managedIdentity + inspect:
				return nil, errors.New("invalid account")
			case createUser:
				if conflict {
					return []byte("conflict"), errors.New("user exists")
				}
				return []byte("sole"), nil
			default:
				t.Fatal("unverified account set as default", args)
			}
			return nil, nil
		}
		if err := Initialize(t.Context(), run, name, true, nil); err == nil || strings.Contains(err.Error(), "同名") != conflict {
			t.Fatal(err)
		}
	}
}

func TestManagedAccountDispatch(t *testing.T) {
	const name = "Ubuntu-24.04"
	account := Account{name}
	for _, args := range [][]string{
		{"--list", "--verbose"},
		{"--distribution", "Debian", "--exec", "/bin/sh", "-c", probe},
		{"--distribution", name, "--user", "root", "--exec", "/bin/sh", "-c", installPackages},
	} {
		if !slices.Equal(args, account.Args(args...)) {
			t.Fatal("rewrote", args)
		}
	}
	for _, script := range []string{installCLI, probe, status, start, login, "relay"} {
		run := account.Bind(func(_ context.Context, args ...string) ([]byte, error) {
			if !slices.Equal(args, []string{"--distribution", name, "--user", "csmanager", "--exec", "/bin/sh", "-c", script}) {
				t.Fatal(args)
			}
			return nil, nil
		})
		if _, err := inDistro(t.Context(), run, name, script); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListDoesNotHideWSLErrors(t *testing.T) {
	failure := errors.New("service unavailable")
	run := func(context.Context, ...string) ([]byte, error) { return nil, failure }
	if _, err := List(t.Context(), run); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if got := distros([]byte("  Ubuntu-24.04   Installing    2\n* Debian    Running     2\n")); !slices.Equal(got, []string{"Debian"}) {
		t.Fatal(got)
	}
	if strings.Contains(createUser, "sudo") || !strings.Contains(createUser, "--password '!'") {
		t.Fatal("unexpected privileged login")
	}
}

func TestLocalizedEmptyListAndNameConflicts(t *testing.T) {
	run := func(context.Context, ...string) ([]byte, error) {
		return []byte("未安装发行版。请使用 wsl.exe --list --online 和 wsl.exe --install <Distro>"), errors.New("exit 1")
	}
	if names, err := List(t.Context(), run); len(names) != 0 || err != nil {
		t.Fatal(names, err)
	}
	if err := CheckNewName(t.Context(), run, "Ubuntu-24.04"); err != nil {
		t.Fatal(err)
	}
	existing := func(ctx context.Context, args ...string) ([]byte, error) {
		if !slices.Equal(args, []string{"--list", "--all", "--quiet"}) {
			t.Fatal(args)
		}
		return []byte("Debian\r\nubuntu-24.04\r\n"), nil
	}
	if err := CheckNewName(t.Context(), existing, "Ubuntu-24.04"); err == nil {
		t.Fatal("existing name allowed")
	}
}
