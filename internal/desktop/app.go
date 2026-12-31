// Package desktop runs the CS Manager GUI and dispatches command-line requests.
package desktop

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/ZhuYanTech/CS-Manager/internal/science"
	"github.com/egoist/mygo"
)

var managerInitialPath = science.InstalledPath

var buildVersion string

// Run starts the desktop manager or dispatches a command-line invocation.
func Run(version string) {
	buildVersion = version
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-psn_") && !launchWorkspaceOnOpen(os.Args[1:]) {
		if err := science.RunCLI(os.Args[1:], version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	mygo.App.SetName("CS Manager")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	w := &window{page: homePage, path: managerInitialPath(), library: loadModels(prefsFile())}
	w.appearance = loadAppearance(w.library.file)
	mygo.Theme.SetSource(appearances[w.appearance].source)
	w.desktop()
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
