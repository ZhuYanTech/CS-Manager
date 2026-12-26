package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Artwork in a 700 × 450 view box. Keep the strongest markings at the
// edges so the launcher controls sit on a quiet field in both appearances.
var (
	mineralFacets = ui.MustParsePath(`M455 0 H700 V105 L629 82 Z
		M700 109 V196 L669 164 L629 82 Z
		M0 332 L71 367 L168 450 H93 L37 387 L0 371 Z`)
	mineralSeams = ui.MustParsePath(`M431 0 L620 89 L672 176 L700 201
		M472 0 L635 76 L700 99 M558 0 L655 56 L700 68
		M616 0 L664 29 L700 40 M633 78 L676 145 L700 162
		M0 317 L84 361 L188 450 M0 354 L48 382 L118 450
		M0 387 L23 399 L70 450`)
	jadeBands = ui.MustParsePath(`M377 0 C504 31 517 91 617 89 Q672 86 700 129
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
	mineralLight = backdropPalette{ui.Hex("#f2f2fc"), ui.Hex("#ced5ec"), ui.Hex("#62749e")}
	mineralDark  = backdropPalette{ui.Hex("#303449"), ui.Hex("#1c2234"), ui.Hex("#98a6d4")}
	jadeLight    = backdropPalette{ui.Hex("#eaf4ec"), ui.Hex("#c4dcd1"), ui.Hex("#588471")}
	jadeDark     = backdropPalette{ui.Hex("#2b3c38"), ui.Hex("#192b26"), ui.Hex("#8fbba8")}
)

func launcherBackdrop(c *ui.Context, custom bool) {
	box := ui.Box(c).Key("launcher-backdrop").Absolute().Left(0).Top(0).Fill().ZIndex(-1).PassThrough()
	var target float32
	if custom {
		target = 1
	}
	// One stable channel starts at the initial mode, samples its current
	// value on reversal, and snaps to the target under Reduce Motion.
	mix := box.AnimateWith("mode", target, 320*time.Millisecond, ui.EaseInOut)
	mineral, jade := mineralLight, jadeLight
	if c.Theme().Dark {
		mineral, jade = mineralDark, jadeDark
	}
	box.LinearGradient(ui.LinearGradient{
		Angle: 128, From: mineral.highlight.Mix(jade.highlight, mix), To: mineral.shade.Mix(jade.shade, mix),
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		transform := ui.Scaling(r.W/700, r.H/450).Then(ui.Translation(r.X, r.Y))
		p.Clip(r, 0, func() {
			p.Transform(transform, 0, 0, func() {
				if mix < 1 {
					p.FillPath(mineralFacets, mineral.ink.Alpha(.13*(1-mix)))
					p.StrokePath(mineralSeams, 1, mineral.ink.Alpha(.27*(1-mix)))
				}
				if mix > 0 {
					p.FillPath(jadeBands, jade.ink.Alpha(.13*mix))
					p.StrokePath(jadeVeins, 1.25, jade.ink.Alpha(.27*mix))
				}
			})
		})
	})
}
