package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	settingsTab     = 2
	navigationWidth = 352
	toolbarHeight   = 35
	pageDuration    = 320 * time.Millisecond
)

type segmentOption struct {
	label    string
	icon     *ui.SVG
	logo     *ui.Bitmap
	disabled bool
}

type segmentStyle struct {
	width, height float32
	iconsOnly     bool
}

// The track owns a single moving highlight. Its leading edge travels a little
// faster than its trailing edge. Both retarget from their current positions.
func segmentHighlight(c *ui.Context, track ui.Element, style segmentStyle, count, selected int) {
	t := c.Theme()
	surface := t.Surface
	if t.Dark {
		surface = t.Surface.Mix(t.Text, .2)
	}
	const inset, gap = 3, 2
	stride := (style.width - 2*inset + gap) / float32(count)
	front := track.AnimateWith("front", float32(selected), pageDuration, ui.EaseOut)
	back := track.AnimateWith("back", float32(selected), pageDuration, ui.EaseInOut)
	x := (front + back) * stride / 2
	stretch := (max(front, back) - min(front, back)) * stride * .22
	ui.Box(c.Key("highlight")).Absolute().ZIndex(-1).PassThrough().
		Left(inset+x-stretch).Top(inset).Size(stride-gap+2*stretch, style.height-2*inset).
		Radius(7).Background(surface).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, .14)).
		Transition(launcherColors)
}

// Keep the same track, selection, keyboard and accessibility behavior for all
// three controls. Only the appearance selector omits its text labels.
func iconSegments(c *ui.Context, label string, index *int, options []segmentOption, style segmentStyle) ui.Element {
	t := c.Theme()
	group := ui.SegmentedBase(c, index, len(options))
	trackMotion := launcherColors
	if style.iconsOnly && !c.Preferences().ReduceMotion {
		trackMotion.Enter = &ui.Motion{X: 8, Scale: .94}
		trackMotion.Exit = &ui.Motion{X: 8, Scale: .94}
	}
	group.Track.Label(label).AlignItems(ui.Stretch).Radius(10).Padding(3).Gap(2).
		Background(t.Background.Mix(t.Text, .08)).Transition(trackMotion).Children(func() {
		segmentHighlight(c, group.Track, style, len(options), *index)
		for i, option := range options {
			item := group.Segment(i).Label(option.label).Disabled(option.disabled).
				Justify(ui.Center).AlignItems(ui.Center).Gap(4).Radius(7).TextColor(t.TextMuted)
			if style.iconsOnly {
				item.Tooltip(option.label)
			}
			if i == *index {
				item.TextColor(accentInk(t)).FontWeight(600)
			} else if item.Hovered() {
				item.Background(t.SurfaceHover.Alpha(.6)).TextColor(t.Text)
			}
			item.Transition(launcherColors).Children(func() {
				switch {
				case option.logo != nil:
					ui.Image(c, option.logo).Size(22, 22)
				case style.iconsOnly:
					ui.Icon(c, option.icon).Size(15, 15)
				default:
					ui.Icon(c, option.icon).Size(17, 17)
				}
				if !style.iconsOnly {
					ui.Text(c, option.label).SingleLine()
				}
			})
		}
	})
	return group.Track.FillEqually().Size(style.width, style.height)
}

// Settings is a destination, never a workspace mode. Keep the launch target
// independent so opening settings cannot alter a running session.
func (w *window) currentTab() int {
	if w.page != "" && w.page != homePage {
		return settingsTab
	}
	return w.workspaceMode
}

func (w *window) navigation(c *ui.Context, active int) {
	busy := w.homeTask.busy()
	options := []segmentOption{
		{label: officialWorkspace, logo: scienceBitmap, disabled: busy && w.workspaceMode != officialWorkspaceMode},
		{label: localWorkspace, logo: managerIcon, disabled: busy && w.workspaceMode != localWorkspaceMode},
		{label: "系统配置", icon: settingsIcon},
	}
	blocked := w.setup.active || w.confirm != "" || w.modelTask.operation == changing
	if iconSegments(c.Key("navigation"), "页面导航", &active, options, segmentStyle{width: navigationWidth, height: toolbarHeight}).Disabled(blocked).Changed() {
		if active == settingsTab {
			w.openSettings()
			return
		}
		if active != w.workspaceMode {
			w.setMode(active)
		}
		w.backHome()
	}
}

func (w *window) toolbar(c *ui.Context, active int) {
	sp := spacing(c)
	ui.Row(c.Key("toolbar")).FillWidth().Padding(sp.bar, sp.inset).Shrink(0).Children(func() {
		ui.Spacer(c)
		w.navigation(c, active)
		ui.Row(c).Grow(1).MinWidth(0).Justify(ui.End).Children(func() {
			if active != settingsTab {
				w.appearanceToggle(c)
			} else if w.feedbackText != "" {
				ui.Box(c).Width(6).Shrink(0)
				w.feedbackLine(c)
			}
		})
	})
}

func (w *window) pageFrame(c *ui.Context, active int, content func()) {
	ui.Column(c.Key("manager")).Fill().Children(func() {
		launcherBackdrop(c, active)
		w.toolbar(c, active)
		stage := ui.Box(c.Key("stage")).FillWidth().Grow(1).MinHeight(0)
		type pageChange struct{ from, to int }
		change := ui.Local(stage, "page", func() pageChange { return pageChange{active, active} })
		if change.to != active {
			*change = pageChange{change.to, active}
		}
		// The launchers share a central axis. Only settings slides in and out.
		var offset float32
		if active == settingsTab {
			offset = 26
		} else if change.from == settingsTab {
			offset = -26
		}
		exit := ui.Motion{X: -offset}
		stage.ChildExit(exit).Children(func() {
			page := ui.Column(c.Key(active)).Fill()
			if !c.Preferences().ReduceMotion {
				ease := ui.EaseInOut
				if offset != 0 {
					ease = ui.EaseOut
				}
				page.Transition(ui.ElementTransition{
					Colors: true, Duration: pageDuration, Ease: ease,
					ExitDuration: 145 * time.Millisecond, ExitEase: ui.EaseOut,
					Enter: &ui.Motion{X: offset}, Exit: &exit,
				})
			}
			page.Children(content)
		})
	})
}
