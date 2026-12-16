package main

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// Match the cool surfaces and blue controls in the CS General settings panel.
// Start from MyGo's appearance defaults so native controls and accessibility
// preferences also apply to menus, focus rings and form elements.
func managerTheme(c *ui.Context) *ui.Theme {
	t := ui.LightTheme().WithAccent(ui.Hex("#2869B6"))
	t.Background = ui.Hex("#F5F6F8")
	t.Surface = ui.Hex("#ECEFF2")
	t.SurfaceHover = ui.Hex("#E3E7EC")
	t.SurfacePressed = ui.Hex("#DCE8F6")
	t.Border = ui.Hex("#D3D8DF")
	t.Text = ui.Hex("#14171B")
	t.TextMuted = ui.Hex("#535C68")
	t.Success = ui.Hex("#396755")
	t.Warning = ui.Hex("#875B24")
	if c.Theme().Dark {
		t = ui.DarkTheme().WithAccent(ui.Hex("#8ABCF6"))
		t.Background = ui.Hex("#22252A")
		t.Surface = ui.Hex("#191C20")
		t.SurfaceHover = ui.Hex("#30353C")
		t.SurfacePressed = ui.Hex("#364353")
		t.Border = ui.Hex("#41464F")
		t.Text = ui.Hex("#F6F7F9")
		t.TextMuted = ui.Hex("#B4BAC2")
		t.Success = ui.Hex("#8ABCF6")
		t.Warning = ui.Hex("#E0B576")
	}
	t.Radius = 8
	if runtime.GOOS == "darwin" {
		t.Radius = 7
		if t.Dark {
			t.Surface = ui.Hex("#212429")
			t.Success = ui.Hex("#79D2AF")
		} else {
			t.Surface = ui.Hex("#F9FAFC")
			t.SurfaceHover = ui.Hex("#ECF1F8")
			t.Border = ui.Hex("#D9DEE6")
			t.Success = ui.Hex("#227256")
		}
	}
	p := c.Preferences()
	// Keep the application's accent and use the other desktop preferences.
	p.Accent = ui.Transparent
	return t.WithPreferences(p)
}
