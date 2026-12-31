package desktop

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const appearanceWidth = 100

// The zero value follows the host, including changes while the app is open.
var appearances = [...]struct {
	source mygo.ThemeSource
	label  string
	icon   *ui.SVG
}{
	{mygo.ThemeSystem, "跟随系统", desktopIcon},
	{mygo.ThemeLight, "浅色", lineIcon(`<circle cx="12" cy="12" r="4.2"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>`)},
	{mygo.ThemeDark, "深色", lineIcon(`<path d="M21 13A9 9 0 0 1 11 3 9.1 9.1 0 1 0 21 13Z"/>`)},
}

func appearanceFile(models string) string {
	if models == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(models), "appearance")
}

func loadAppearance(models string) int {
	data, err := os.ReadFile(appearanceFile(models))
	if err == nil {
		for i, option := range appearances {
			if mygo.ThemeSource(data) == option.source {
				return i
			}
		}
	}
	return 0
}

func (w *window) appearanceToggle(c *ui.Context) {
	options := make([]segmentOption, len(appearances))
	for i, option := range appearances {
		options[i] = segmentOption{label: option.label, icon: option.icon}
	}
	style := segmentStyle{width: appearanceWidth, height: toolbarHeight, iconsOnly: true}
	if iconSegments(c.Key("appearance"), "外观", &w.appearance, options, style).Changed() {
		source := appearances[w.appearance].source
		if w.win != nil {
			mygo.Theme.SetSource(source)
		}
		file := appearanceFile(w.library.file)
		if file == "" || writePreference(file, []byte(source)) != nil {
			w.toast = "外观已切换，未能保存到本机"
		}
	}
}
