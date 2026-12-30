//go:build !windows

package main

import "os/exec"

var managerCommand = exec.CommandContext
