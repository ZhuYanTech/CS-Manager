package desktop

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Zero means no successful check. On coarse clocks a complete catalog read
// can fit into one tick, which the UI should report as "<1 ms".
func catalogLatency(elapsed time.Duration) time.Duration {
	return max(elapsed, time.Nanosecond)
}

// Connection feedback describes a successful catalog read, never an inference.
func connectionDot(c *ui.Context) {
	ui.Box(c).Size(9, 9).Radius(5).Shrink(0).Background(ui.Hex("#16A34A")).Label("模型目录可用")
}

func connectionStatus(c *ui.Context, elapsed time.Duration, label string) {
	ui.Row(c).MaxWidth(500).Gap(7).Children(func() {
		if elapsed > 0 {
			connectionDot(c)
			latency := fmt.Sprintf("%d ms", elapsed.Milliseconds())
			if elapsed < time.Millisecond {
				latency = "<1 ms"
			}
			label += " · " + latency
		}
		ui.Text(c, label).SingleLine().MinWidth(0).Role(ui.RoleStatus).Tooltip(label)
	})
}

func (w *window) recordCheck(p modelPrefs, d time.Duration) {
	if w.checked == nil {
		w.checked = make(map[modelPrefs]time.Duration)
	}
	w.checked[p] = d
}

func (w *window) checkLatency(p modelPrefs) time.Duration {
	switch p.Protocol {
	case chatGPTProtocol:
		if s := w.subscription; s != nil {
			for _, m := range s.catalog.Models {
				if m.ID == p.Model {
					return s.elapsed
				}
			}
		}
	case magpieProtocol:
		if g := &w.gateway; g.base == p.Base && g.key.APIKey == w.sessionKeys[p] && slices.Contains(g.ids, p.Model) {
			return g.elapsed
		}
	default:
		return w.checked[p]
	}
	return 0
}
