package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/ZhuYanTech/CS-Manager/internal/magpie"
	"github.com/egoist/mygo/ui"
)

type gatewaySource struct {
	checkedAt            time.Time
	base, version, model string
	elapsed              time.Duration
	key                  sessionKey
	ids                  []string
	task                 activity
	cancel               context.CancelFunc
}

var discoverGateway = magpie.Discover

func (g *gatewaySource) preference() modelPrefs {
	return modelPrefs{Protocol: magpieProtocol, Base: g.base, Model: g.model}
}

func (w *window) syncGateway() {
	if len(w.library.items) > 0 && w.library.items[0].Protocol == magpieProtocol {
		w.syncCatalog(w.library.items[0])
	}
}

func (w *window) scanGateway(automatic bool) {
	g := &w.gateway
	if g.task.busy() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	g.cancel = cancel
	base, key := g.base, g.key.APIKey
	// Auto-detection is anonymous, even when a new endpoint uses the same port.
	if automatic {
		g.key.clear()
		key = localmodel.APIKey{}
	}
	g.ids = nil
	g.elapsed = 0
	w.syncGateway()
	g.version = ""
	w.job(&g.task, reading, "正在检测 Magpie 网关…", func() (func(), error) {
		defer cancel()
		start := time.Now()
		var gateway magpie.Gateway
		var err error
		if automatic {
			gateway, err = discoverGateway(ctx)
		} else {
			gateway, err = magpie.Verify(ctx, base)
		}
		var ids []string
		if err == nil {
			ids, err = key.ProviderCatalog(ctx, gateway.Base, localmodel.OpenAI)
		}
		elapsed := catalogLatency(time.Since(start))
		return func() {
			g.cancel = nil
			if gateway.Base != "" {
				g.base, g.version = gateway.Base, gateway.Version
			} else if automatic {
				g.base = magpie.DefaultBase
			}
			if len(ids) == 0 || err != nil {
				g.model = ""
				return
			}
			g.ids, g.elapsed, g.checkedAt = ids, elapsed, time.Now()
			w.syncGateway()
			if !slices.Contains(ids, g.model) {
				g.model = ids[0]
				for _, p := range w.library.items {
					if p.Protocol == magpieProtocol && p.Base == g.base && slices.Contains(ids, p.Model) {
						g.model = p.Model
						break
					}
				}
			}
		}, err
	})
}

func (w *window) gatewayView(c *ui.Context) {
	g, t := &w.gateway, c.Theme()
	busy := g.task.busy() || w.modelTask.busy()
	ready := g.version != "" && slices.Contains(g.ids, g.model)
	ui.Column(c.Key("magpie")).FillWidth().Gap(9).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Padding(10).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "Magpie 本机网关").FontSize(15).Bold()
				if ready {
					connectionStatus(c, g.elapsed, fmt.Sprintf("%s · %d 个模型", g.version, len(g.ids)))
				} else if g.version != "" {
					ui.Text(c, "已识别 Magpie · "+g.version).TextColor(t.TextMuted)
				} else {
					ui.Text(c, "由 Magpie 管理服务商和账号").TextColor(t.TextMuted)
				}
			})
			ui.Button(c.Key("gateway-detect"), "自动检测").Disabled(busy).OnClick(func() { w.scanGateway(true) })
		})
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, "Base URL").Width(78)
			if ui.TextInput(c.Key("gateway-url"), &g.base).Label("Magpie 地址").Placeholder(magpie.DefaultBase).Grow(1).MinWidth(0).Disabled(busy).Changed() {
				g.key.clear()
				g.elapsed = 0
				g.ids, g.model, g.version, g.task = nil, "", "", activity{}
				w.syncGateway()
			}
		})
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, "网关密钥").Width(78)
			if g.key.field(c, "gateway-key", busy).Label("网关密钥").Changed() {
				g.elapsed = 0
				g.ids, g.model, g.task = nil, "", activity{}
				w.syncGateway()
			}
			ui.Button(c.Key("gateway-refresh"), "获取模型").Disabled(busy || strings.TrimSpace(g.base) == "").OnClick(func() { w.scanGateway(false) })
		})
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, "模型").Width(78)
			if len(g.ids) == 0 {
				ui.Text(c, "等待获取模型列表").TextColor(t.TextMuted)
			} else {
				picker := ui.Select
				if len(g.ids) > 10 {
					picker = ui.Combobox
				}
				picker(c.Key("gateway-model"), &g.model, g.ids).Label("Magpie 模型").Grow(1).MinWidth(0).Disabled(busy)
			}
		})
		ui.Text(c, "只查询本机网关的模型目录。").FillWidth().LineHeight(1.45).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Spacer(c)
			p := g.preference()
			preferred := len(w.library.items) > 0 && w.library.items[0] == p && g.key.APIKey == w.sessionKeys[p]
			label := "设为首选"
			if preferred {
				label = "已设为首选"
			}
			ui.Button(c.Key("gateway-prefer"), label).Disabled(preferred || busy || !ready || w.library.loadErr != nil).OnClick(func() { w.preferSource(p, g.key.APIKey, &g.task) })
		})
		g.task.feedback(c)
		if w.modelTask.operation == changing {
			w.modelTask.feedback(c)
		}
	})
}
