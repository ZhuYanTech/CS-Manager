package main

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLauncherBackdropLayersAndAppearance(t *testing.T) {
	const width, height = 350, 225
	var custom, clicked bool
	foreground := ui.Hex("#cd4265")
	screen := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(width, height).Children(func() {
			launcherBackdrop(c, custom)
			ui.Box(c).Size(24, 20).Background(foreground).OnClick(func() { clicked = true })
		})
	}, width, height)
	screen.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, dark := range []bool{false, true} {
		screen.SetDark(dark)
		for _, custom = range []bool{false, true} {
			screen.Frame()
			img := screen.Image()
			for _, point := range [][2]int{{width - 1, 0}, {0, height - 1}, {width - 1, height - 1}, {width / 2, height / 2}} {
				v := img.RGBAAt(point[0], point[1])
				if v.A != 255 || (v.G < 100) != dark || custom && v.G <= v.B || !custom && v.B <= v.G {
					t.Fatalf("dark=%v custom=%v pixel at %v has unexpected palette: %v", dark, custom, point, v)
				}
			}
			// The seams and veins create local contrast in the margins, even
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
				t.Fatalf("dark=%v custom=%v texture yielded only %d edges", dark, custom, edges)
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
	custom := true
	screen := ui.NewTester(func(c *ui.Context) { launcherBackdrop(c, custom) }, 160, 100)
	sample := func() color.RGBA { return screen.Image().RGBAAt(80, 50) }
	screen.Frame()
	jade := sample()
	custom = false
	screen.Frame()
	if sample() != jade || !screen.FramePending() {
		t.Fatal("transition must start from the displayed custom mode")
	}
	screen.Advance(160 * time.Millisecond)
	screen.Frame()
	mid := sample()
	custom = true
	screen.Frame()
	if sample() != mid || mid.B <= jade.B {
		t.Fatalf("discontinuous reversal: start %v, midpoint %v, reversed %v", jade, mid, sample())
	}
	screen.Advance(time.Second)
	if sample() != jade || screen.FramePending() {
		t.Fatal("reversed transition failed to settle back at custom mode")
	}
	custom = false
	screen.Frame()
	screen.Advance(80 * time.Millisecond)
	screen.SetPreferences(ui.Preferences{ReduceMotion: true})
	mineral := sample()
	if mineral.B <= mid.B || screen.FramePending() {
		t.Fatalf("enabling Reduce Motion mid-transition failed to settle: %v", mineral)
	}
	custom = true
	screen.Frame()
	if sample() != jade || screen.FramePending() {
		t.Fatal("Reduce Motion must apply the new mode on its first frame")
	}
}
