package desktop

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

type launchProgress struct {
	started     time.Time
	title       string
	icon        *ui.SVG
	step, total int
	detail      string
}

type launchReport func(step int, detail string)

func (w *window) launchJob(web bool, steps int, first string, work func(launchReport) (func(), error)) {
	p := &launchProgress{title: "正在启动 APP", icon: desktopIcon, total: steps, detail: first}
	if web {
		p.title, p.icon = "正在打开网页端", browserIcon
	}
	w.progressJob(changing, p, work)
}

// Install the first stage synchronously so even a slow first check is visible.
// Only the UI thread mutates progress. Ignore callbacks from an earlier launch.
func (w *window) progressJob(op operation, p *launchProgress, work func(launchReport) (func(), error)) {
	if w.homeTask.busy() {
		return
	}
	p.started, p.step = time.Now(), 1
	w.launch = p
	w.job(&w.homeTask, op, p.detail, func() (func(), error) {
		done, err := work(func(step int, detail string) {
			w.post(func() {
				if w.launch == p {
					p.step, p.detail = step, detail
				}
			})
		})
		return func() {
			w.launch = nil
			if done != nil {
				done()
			}
		}, err
	})
}

func (p *launchProgress) view(c *ui.Context) {
	t := c.Theme()
	elapsed := max(0, c.Now().Sub(p.started))
	c.After(time.Second - elapsed%time.Second)
	ui.Row(c).FillWidth().Gap(9).Children(func() {
		ui.Icon(c, p.icon).FontSize(t.Rem(1.4)).TextColor(t.Accent)
		ui.Text(c, p.title).FontSize(t.Rem(1.1)).FontWeight(650)
		ui.Text(c, p.detail).Grow(1).MinWidth(0).SingleLine().Role(ui.RoleStatus).Tooltip(p.detail)
		ui.Text(c, fmt.Sprintf("第 %d/%d 步", p.step, p.total)).TextColor(t.Accent).FontWeight(600)
		ui.Text(c, fmt.Sprintf("已用 %d 秒", elapsed/time.Second)).TextColor(t.TextMuted)
	})
	// Completed stages are solid. Only the active stage animates, since the
	// duration of a signature check or process startup is not predictable.
	ui.Row(c).FillWidth().Gap(5).Children(func() {
		for step := 1; step <= p.total; step++ {
			switch {
			case step == p.step:
				ui.Progress(c, -1).Label(p.detail).Grow(1).Height(5).Background(t.Accent.Alpha(.18))
			case step < p.step:
				ui.Row(c).Grow(1).Height(5).Radius(3).Background(t.Accent)
			default:
				ui.Row(c).Grow(1).Height(5).Radius(3).Background(t.Border)
			}
		}
	})
}
