package desktop

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// In the 700 × 450 view box, project a helix along the diagonal at
// the top right. Sample both strands together so every rung meets them.
func helixPaths() (strands, pairs *ui.Path) {
	strands, pairs = new(ui.Path), new(ui.Path)
	for _, sign := range []float32{-1, 1} {
		for i := -72; i <= 72; i++ {
			x, y := 599+float32(i*2), 50+float32(i*2)
			offset := sign * 18 * float32(math.Sin(float64(i)*math.Pi/48))
			if i == -72 {
				strands.MoveTo(x-offset, y+offset)
			} else {
				strands.LineTo(x-offset, y+offset)
			}
			if sign == 1 && i%6 == 0 && i%48 != 0 {
				pairs.MoveTo(x-offset, y+offset).LineTo(x+offset, y-offset)
			}
		}
	}
	return strands, pairs
}

var (
	strands, basePairs = helixPaths()
	jadeBands          = ui.MustParsePath(`M377 0 C504 31 517 91 617 89 Q672 86 700 129
		V160 Q668 104 613 108 C508 108 477 42 377 0 Z
		M0 308 C61 323 53 379 116 400 Q167 415 198 450 H168
		Q146 426 111 414 C42 392 52 339 0 318 Z`)
	jadeVeins = ui.MustParsePath(`M405 0 C505 36 529 83 615 81 Q670 78 700 113
		M476 0 C532 38 560 59 625 59 Q676 59 700 79
		M536 0 Q569 35 617 40 T700 56
		M612 108 Q636 112 660 140 T700 178
		M0 291 C72 311 63 372 127 392 Q180 409 218 450
		M0 341 C38 352 42 397 94 421 Q134 435 143 450`)
)

type backdropPalette struct {
	highlight, shade, ink ui.Color
}

var (
	clayLight = backdropPalette{ui.Hex("#FFFCF8"), ui.Hex("#F9E5DB"), scienceOrange}
	clayDark  = backdropPalette{ui.Hex("#372D29"), ui.Hex("#24201F"), ui.Hex("#F6AD94")}
	blueLight = backdropPalette{ui.Hex("#DFEBFD"), ui.Hex("#F1F6FF"), ui.Hex("#5386C6")}
	blueDark  = backdropPalette{ui.Hex("#202F46"), ui.Hex("#162239"), ui.Hex("#8ABCF6")}
	jadeLight = backdropPalette{ui.Hex("#F6FAF5"), ui.Hex("#D9EBE2"), ui.Hex("#407968")}
	jadeDark  = backdropPalette{ui.Hex("#2b3c38"), ui.Hex("#192b26"), ui.Hex("#8fbba8")}
)

func launcherBackdrop(c *ui.Context, active int) {
	box := ui.Box(c).Key("launcher-backdrop").Absolute().Left(0).Top(0).Fill().ZIndex(-1).PassThrough()
	clay, jade, blue := clayLight, jadeLight, blueLight
	if c.Theme().Dark {
		clay, jade, blue = clayDark, jadeDark, blueDark
	}
	// Independent weights keep a direct Science → Settings switch free of
	// green. Normalize during interruptions so three layers never pile up.
	var weights [3]float32
	weights[active] = 1
	for i, target := range weights {
		weights[i] = box.AnimateWith(i, target, pageDuration, ui.EaseInOut)
	}
	sum := weights[0] + weights[1] + weights[2]
	science, custom, settings := weights[0]/sum, weights[1]/sum, weights[2]/sum
	blend := func(a, b, d ui.Color) ui.Color {
		if settings == 1 {
			return d
		}
		return a.Mix(b, custom/(science+custom)).Mix(d, settings)
	}
	box.LinearGradient(ui.LinearGradient{
		Angle: 128, From: blend(clay.highlight, jade.highlight, blue.highlight), To: blend(clay.shade, jade.shade, blue.shade),
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		transform := ui.Scaling(r.W/700, r.H/450).Then(ui.Translation(r.X, r.Y))
		p.Clip(r, 0, func() {
			p.Transform(transform, 0, 0, func() {
				if science > 0 {
					draw := func() {
						p.StrokePath(strands, 2.5, clay.ink.Alpha(.19*science))
						p.StrokePath(basePairs, 1.5, clay.ink.Alpha(.15*science))
					}
					draw()
					p.Transform(ui.Scaling(-1, -1).Then(ui.Translation(700, 450)), 0, 0, draw)
				}
				if custom > 0 {
					p.FillPath(jadeBands, jade.ink.Alpha(.13*custom))
					p.StrokePath(jadeVeins, 1.25, jade.ink.Alpha(.27*custom))
				}
				if settings > 0 {
					p.StrokePath(settingsOrbits, 1, blue.ink.Alpha(.17*settings))
				}
			})
		})
	})
}
