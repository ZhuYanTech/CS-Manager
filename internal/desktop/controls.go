package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

func lineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + path + `</svg>`))
}

var (
	launchReadyIcon = lineIcon(`<circle cx="12" cy="12" r="9"/><path d="m8 12 2.7 2.7 5.3-5.5"/>`)
	desktopIcon     = lineIcon(`<rect x="2" y="3.5" width="20" height="14" rx="2.5"/><path d="M8 21h8m-4-3.5V21"/>`)
	checkIcon       = lineIcon(`<path d="m5 12 4 4 10-10"/>`)
	packageIcon     = lineIcon(`<path d="M12 2 21 7v10l-9 5-9-5V7L12 2ZM3 7l9 5 9-5m-9 5v10M7.5 4.5l9 5"/>`)
	modelIcon       = lineIcon(`<path d="m12 2 10 5-10 5L2 7l10-5Zm-10 10 10 5 10-5M2 17l10 5 10-5"/>`)
	browserIcon     = lineIcon(`<circle cx="12" cy="12" r="9.5"/><ellipse cx="12" cy="12" rx="4.5" ry="9.5"/><path d="M3 12h18"/>`)
	stopIcon        = lineIcon(`<rect x="5" y="5" width="14" height="14" rx="2" fill="currentColor"/>`)
	reloadIcon      = lineIcon(`<path d="M20 4v6h-6M4 20v-6h6M4 9a8.5 8.5 0 0 1 14-3l2 4M20 15a8.5 8.5 0 0 1-14 3l-2-4"/>`)
)

var launcherColors = ui.ElementTransition{Colors: true, Duration: 140 * time.Millisecond}

func iconButton(c *ui.Context, label string, icon *ui.SVG, primary bool) ui.Element {
	makeButton := ui.Button
	if primary {
		makeButton = ui.PrimaryButton
	}
	return makeButton(c, "").Label(label).Gap(7).Transition(launcherColors).Children(func() {
		ui.Icon(c, icon).FontSize(c.Theme().Rem(1.08))
		ui.Text(c, label).SingleLine()
	})
}

func footerButton(c *ui.Context, label string, icon *ui.SVG, primary bool) ui.Element {
	return iconButton(c, label, icon, primary).Size(136, 38).Justify(ui.Center).Radius(10).Padding(0, 6).Shrink(0)
}
