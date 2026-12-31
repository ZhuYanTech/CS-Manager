package desktop

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// Center of the orange gradient in resources/science.png.
var scienceOrange = ui.Hex("#DB6F4C")

func launcherTheme(c *ui.Context, custom bool) *ui.Theme {
	t := ui.LightTheme()
	t.Background = ui.Hex("#FAF9F6")
	t.Surface = ui.Hex("#FFFEFB")
	t.SurfaceHover = ui.Hex("#F2EEE8")
	t.SurfacePressed = ui.Hex("#F1E1D5")
	t.Border = ui.Hex("#DBD7CE")
	t.Text = ui.Hex("#282721")
	t.TextMuted = ui.Hex("#65635B")
	if c.Theme().Dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#242421")
		t.Surface = ui.Hex("#292824")
		t.SurfaceHover = ui.Hex("#353530")
		t.SurfacePressed = ui.Hex("#46403A")
		t.Border = ui.Hex("#484841")
		t.Text = ui.Hex("#F6F5F0")
		t.TextMuted = ui.Hex("#C2BFB6")
	} else if runtime.GOOS == "darwin" {
		t.Surface = ui.Hex("#FEFDFB")
		t.SurfaceHover = ui.Hex("#F6F3EE")
		t.Border = ui.Hex("#E3DED5")
	}
	if custom {
		accent := ui.Hex("#176959")
		if t.Dark {
			accent = ui.Hex("#8BD9B9")
		}
		t = t.WithAccent(accent)
	} else {
		t = t.WithAccent(scienceOrange)
		// Keep the lettering legible on the logo color in all button states.
		t.AccentText = ui.Hex("#211510")
		t.AccentHover = scienceOrange.Mix(ui.Hex("#FFFFFF"), .14)
		t.AccentPressed = scienceOrange.Mix(ui.Hex("#000000"), .06)
	}
	return desktopPreferences(c, t)
}

// Use a darker or lighter shade for small labels on the launcher paper.
func accentInk(t *ui.Theme) ui.Color {
	if t.Accent == scienceOrange {
		return t.Accent.Mix(t.Text, .32)
	}
	return t.Accent
}

func managerTheme(c *ui.Context) *ui.Theme {
	t := ui.LightTheme().WithAccent(ui.Hex("#2869B6"))
	t.Background = ui.Hex("#F5F6F8")
	t.Surface = ui.Hex("#ECEFF2")
	t.SurfaceHover = ui.Hex("#E3E7EC")
	t.SurfacePressed = ui.Hex("#DCE8F6")
	t.Border = ui.Hex("#D3D8DF")
	t.Text = ui.Hex("#14171B")
	t.TextMuted = ui.Hex("#535C68")
	if c.Theme().Dark {
		t = ui.DarkTheme().WithAccent(ui.Hex("#8ABCF6"))
		t.Background = ui.Hex("#22252A")
		t.Surface = ui.Hex("#191C20")
		t.SurfaceHover = ui.Hex("#30353C")
		t.SurfacePressed = ui.Hex("#364353")
		t.Border = ui.Hex("#41464F")
		t.Text = ui.Hex("#F6F7F9")
		t.TextMuted = ui.Hex("#B4BAC2")
		if runtime.GOOS == "darwin" {
			t.Surface = ui.Hex("#212429")
		}
	} else if runtime.GOOS == "darwin" {
		t.Surface = ui.Hex("#F9FAFC")
		t.SurfaceHover = ui.Hex("#ECF1F8")
		t.Border = ui.Hex("#D9DEE6")
	}
	return desktopPreferences(c, t)
}

func desktopPreferences(c *ui.Context, t *ui.Theme) *ui.Theme {
	t.Radius = 8
	t.Success = ui.Hex("#396755")
	t.Warning = ui.Hex("#875B24")
	if t.Dark {
		t.Success = ui.Hex("#79D2AF")
		t.Warning = ui.Hex("#E0B576")
	}
	if runtime.GOOS == "darwin" {
		t.Radius = 7
		if !t.Dark {
			t.Success = ui.Hex("#227256")
		}
	}
	p := c.Preferences()
	// Keep the page accent, retaining the desktop accessibility preferences.
	p.Accent = ui.Transparent
	return t.WithPreferences(p)
}
