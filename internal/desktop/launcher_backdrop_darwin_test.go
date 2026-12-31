package desktop

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLauncherBackdropLayersAndAppearance(t *testing.T) {
	const width, height = 350, 225
	var active int
	var clicked bool
	foreground := ui.Hex("#cd4265")
	screen := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(width, height).Children(func() {
			launcherBackdrop(c, active)
			ui.Box(c).Size(24, 20).Background(foreground).OnClick(func() { clicked = true })
		})
	}, width, height)
	screen.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, dark := range []bool{false, true} {
		screen.SetDark(dark)
		for _, active = range []int{officialWorkspaceMode, localWorkspaceMode, settingsTab} {
			screen.Frame()
			img := screen.Image()
			for _, point := range [][2]int{{width - 1, 0}, {0, height - 1}, {width - 1, height - 1}, {width / 2, height / 2}} {
				v := img.RGBAAt(point[0], point[1])
				if v.A != 255 || (v.G < 100) != dark || active == localWorkspaceMode && v.G <= v.B || active == officialWorkspaceMode && v.R <= v.B || active == settingsTab && v.B <= v.R {
					t.Fatalf("dark=%v tab=%v pixel at %v has unexpected palette: %v", dark, active, point, v)
				}
			}
			// The strands and veins create local contrast in the margins, even
			// where the underlying wash barely changes over a single pixel.
			edges := 0
			for y := 0; y < height/3; y++ {
				for x := width * 2 / 3; x < width-1; x++ {
					delta := int(img.RGBAAt(x, y).G) - int(img.RGBAAt(x+1, y).G)
					if delta > 4 || delta < -4 {
						edges++
					}
				}
			}
			if edges < 20 {
				t.Fatalf("dark=%v tab=%v texture yielded only %d edges", dark, active, edges)
			}
			if v := img.RGBAAt(10, 10); v != (color.RGBA{foreground.R, foreground.G, foreground.B, 255}) {
				t.Fatalf("backdrop covered the foreground: %v", v)
			}
		}
	}
	screen.ClickAt(10, 10)
	if !clicked {
		t.Fatal("foreground click missed")
	}
}

func TestLauncherBackdropRetargetsFromDisplayedColor(t *testing.T) {
	active := localWorkspaceMode
	screen := ui.NewTester(func(c *ui.Context) { launcherBackdrop(c, active) }, 160, 100)
	sample := func() color.RGBA { return screen.Image().RGBAAt(80, 50) }
	screen.Frame()
	jade := sample()
	active = officialWorkspaceMode
	screen.Frame()
	if sample() != jade || !screen.FramePending() {
		t.Fatal("transition must start from the displayed custom mode")
	}
	screen.Advance(160 * time.Millisecond)
	screen.Frame()
	mid := sample()
	active = localWorkspaceMode
	screen.Frame()
	if sample() != mid || mid.R <= jade.R {
		t.Fatalf("discontinuous reversal: start %v, midpoint %v, reversed %v", jade, mid, sample())
	}
	screen.Advance(time.Second)
	if sample() != jade || screen.FramePending() {
		t.Fatal("reversed transition failed to settle back at custom mode")
	}
	active = officialWorkspaceMode
	screen.Frame()
	screen.Advance(80 * time.Millisecond)
	screen.SetPreferences(ui.Preferences{ReduceMotion: true})
	clay := sample()
	if clay.R <= mid.R || screen.FramePending() {
		t.Fatalf("enabling Reduce Motion mid-transition failed to settle: %v", clay)
	}
	active = localWorkspaceMode
	screen.Frame()
	if sample() != jade || screen.FramePending() {
		t.Fatal("Reduce Motion must apply the new mode on its first frame")
	}
}
