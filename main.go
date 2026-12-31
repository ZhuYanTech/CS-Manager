// Command cs-manager starts the desktop app or runs a manager command.
package main

import (
	_ "embed"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/desktop"
)

//go:embed VERSION
var version string

func main() {
	desktop.Run(strings.TrimSpace(version))
}
