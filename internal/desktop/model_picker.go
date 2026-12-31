package desktop

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

// A source is an exact saved configuration. The select never receives a key.
type modelOption struct {
	source modelPrefs
	choice modelPrefs
}

func (o modelOption) String() string {
	if o.choice.Name != "" && o.choice.Name != o.choice.Model {
		return o.choice.Name + " · " + o.choice.Model
	}
	return o.choice.Model
}

type pickerCatalog struct {
	ids     []string
	elapsed time.Duration
}

type modelPicker struct {
	pickerValue    modelOption
	pickerCatalogs map[modelPrefs]pickerCatalog
	pickerCancel   context.CancelFunc
	pickerEpoch    int
	legacyChecked  bool
}

func (w *window) cancelModelCheck() {
	if w.pickerCancel != nil {
		w.pickerCancel()
		w.pickerCancel = nil
	}
	w.pickerEpoch++
}

type catalogProbe struct {
	base, protocol string
	key            localmodel.APIKey
}

// Reuse a recent startup or settings probe during a mode switch.
func staleCatalog(at time.Time) bool {
	return !at.IsZero() && time.Since(at) > time.Minute
}

// Snapshot the form on the UI thread, then perform only catalog GET requests.
// Configurations sharing a URL but using different credentials stay independent.
func (w *window) checkModelOptions() {
	w.cancelModelCheck()
	w.pickerCatalogs = nil
	if w.library.loadErr != nil || w.post == nil {
		return
	}
	if len(w.library.items) == 0 {
		w.checkLegacyCatalog()
		return
	}
	sources := make(map[catalogProbe][]modelPrefs)
	var probes []catalogProbe
	for _, p := range w.library.items {
		switch {
		case p.Protocol == chatGPTProtocol:
			if s := w.subscription; s != nil && s.scan != nil && (len(s.catalog.Models) == 0 || staleCatalog(s.checkedAt)) {
				w.refreshSubscription(false)
			}
		case runtime.GOOS != "darwin":
			continue
		case p.Protocol == magpieProtocol:
			g := &w.gateway
			if !g.task.busy() && (g.base != p.Base || g.key.APIKey != w.sessionKeys[p] || !slices.Contains(g.ids, p.Model) || staleCatalog(g.checkedAt)) {
				g.base, g.model = p.Base, p.Model
				g.key.clear()
				g.key.APIKey = w.sessionKeys[p]
				w.scanGateway(false)
			}
		default:
			probe := catalogProbe{p.Base, p.Protocol, w.sessionKeys[p]}
			if _, exists := sources[probe]; !exists {
				probes = append(probes, probe)
			}
			sources[probe] = append(sources[probe], p)
			delete(w.checked, p)
			w.syncCatalog(p)
		}
	}
	if len(probes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	w.pickerCancel = cancel
	epoch := w.pickerEpoch
	w.pickerCatalogs = make(map[modelPrefs]pickerCatalog)
	var workers sync.WaitGroup
	tasks := make(chan catalogProbe, len(probes))
	for _, probe := range probes {
		tasks <- probe
	}
	close(tasks)
	for range min(len(probes), 4) {
		workers.Go(func() {
			for probe := range tasks {
				if ctx.Err() != nil {
					return
				}
				start := time.Now()
				ids, err := probe.key.ProviderCatalog(ctx, probe.base, probe.protocol)
				if err != nil {
					continue
				}
				elapsed := catalogLatency(time.Since(start))
				w.post(func() {
					if w.pickerEpoch != epoch {
						return
					}
					linked := false
					for _, p := range sources[probe] {
						if !slices.Contains(w.library.items, p) || w.sessionKeys[p] != probe.key {
							continue
						}
						if !linked {
							w.pickerCatalogs[p] = pickerCatalog{ids, elapsed}
							linked = true
						}
						if slices.Contains(ids, p.Model) {
							w.recordCheck(p, elapsed)
							w.syncCatalog(p)
						}
					}
				})
			}
		})
	}
	go func() {
		workers.Wait()
		cancel()
		w.post(func() {
			if w.pickerEpoch == epoch {
				w.pickerCancel = nil
			}
		})
	}()
}

func (w *window) modelReady() bool {
	if w.library.loadErr != nil || w.modelTask.busy() {
		return false
	}
	p := w.pickerPreferred()
	if p.Model == "" {
		return false
	}
	if p.Protocol == chatGPTProtocol {
		if w.subscription != nil && w.checkLatency(p) > 0 {
			for _, m := range w.subscription.catalog.Models {
				if m.ID == p.Model {
					return p.Effort == "" || slices.Contains(m.Efforts, p.Effort)
				}
			}
		}
		return false
	}
	return runtime.GOOS == "darwin" && (w.checkLatency(p) > 0 || slices.Contains(w.legacyModels(), p.Model))
}

func (w *window) checkingModels() bool {
	if w.pickerCancel != nil {
		return true
	}
	for _, p := range w.library.items {
		if p.Protocol == chatGPTProtocol && w.subscription != nil && w.subscription.task.busy() ||
			p.Protocol == magpieProtocol && runtime.GOOS == "darwin" && w.gateway.task.busy() {
			return true
		}
	}
	return false
}

func sourceTitle(p modelPrefs) string {
	switch p.Protocol {
	case chatGPTProtocol:
		return "ChatGPT 订阅"
	case magpieProtocol:
		return "Magpie"
	default:
		return "自定义 API · " + p.Base + " · " + p.Protocol
	}
}

type optionGroup struct {
	label   string
	options []modelOption
}

func (w *window) modelGroups() []optionGroup {
	if w.library.loadErr != nil {
		return nil
	}
	var groups []optionGroup
	seen := make(map[modelPrefs]bool)
	add := func(source, choice modelPrefs) {
		if seen[choice] || !localmodel.ValidWorkspaceID(choice.Model) {
			return
		}
		seen[choice] = true
		title := sourceTitle(source)
		i := slices.IndexFunc(groups, func(g optionGroup) bool { return g.label == title })
		if i < 0 {
			i = len(groups)
			groups = append(groups, optionGroup{label: title})
		}
		groups[i].options = append(groups[i].options, modelOption{source, choice})
	}

	// Show named saved choices first, then other models their catalogs offer.
	for _, p := range w.library.items {
		if p.Protocol == chatGPTProtocol {
			if s := w.subscription; s != nil && s.elapsed > 0 {
				for _, m := range s.catalog.Models {
					choice := modelPrefs{Protocol: chatGPTProtocol, Model: m.ID, Effort: m.DefaultEffort}
					if m.ID == p.Model && (p.Effort == "" || slices.Contains(m.Efforts, p.Effort)) {
						choice = p
					}
					add(p, choice)
				}
			}
		} else if runtime.GOOS == "darwin" && w.checkLatency(p) > 0 {
			add(p, p)
		}
	}
	if runtime.GOOS == "darwin" {
		for _, p := range w.library.items {
			ids := w.pickerCatalogs[p].ids
			if g := &w.gateway; p.Protocol == magpieProtocol && g.base == p.Base &&
				g.elapsed > 0 && g.key.APIKey == w.sessionKeys[p] {
				ids = g.ids
			}
			for _, id := range ids {
				choice := p
				choice.Model = id
				if !seen[choice] && slices.Contains(w.library.items, choice) && w.sessionKeys[choice] != w.sessionKeys[p] {
					// Never substitute one saved connection's key for a different one.
					continue
				}
				add(p, choice)
			}
		}
	}
	for _, id := range w.legacyModels() {
		p := w.pickerPreferred()
		choice := p
		choice.Model = id
		add(p, choice)
	}
	return groups
}

// Saving through the drop-down must not also commit an unfinished settings edit.
func (w *window) chooseModel(o modelOption) {
	m := &w.library
	p := o.choice
	if m.loadErr != nil || w.modelTask.busy() || w.homeTask.busy() {
		return
	}
	if !slices.Contains(m.items, o.source) {
		if o.source == w.pickerPreferred() && slices.Contains(w.legacyModels(), p.Model) {
			w.chooseLegacyModel(p.Model)
		}
		return
	}
	if _, err := p.normalized(); err != nil {
		w.toast = err.Error()
		return
	}
	key := w.sessionKeys[o.source]
	next := slices.Clone(m.items)
	if p.Protocol == chatGPTProtocol || p.Protocol == magpieProtocol {
		next = withoutSource(next, p.Protocol)
	} else if i := slices.Index(next, p); i >= 0 {
		next = slices.Delete(next, i, i+1)
	}
	next = slices.Insert(next, 0, p)
	file := m.file
	w.job(&w.modelTask, changing, "正在更新首选模型…", func() (func(), error) {
		if err := saveModels(file, next); err != nil {
			return func() { w.toast = "无法保存首选模型" }, fmt.Errorf("保存失败。%w", err)
		}
		return func() {
			if e := m.edit; e != nil && e.index >= 0 {
				e.index = slices.Index(next, m.items[e.index])
			}
			m.items = next
			w.retainKeys(next)
			w.rememberKey(p, key)
			switch p.Protocol {
			case chatGPTProtocol:
				w.subscription.selectModel(p.Model, p.Effort)
			case magpieProtocol:
				w.gateway.model = p.Model
			default:
				if catalog := w.pickerCatalogs[o.source]; slices.Contains(catalog.ids, p.Model) {
					w.recordCheck(p, catalog.elapsed)
				}
			}
			w.applyPreferred()
		}, nil
	})
}

var pickerChevron = navIcon("M6 9l6 6 6-6")

func (w *window) modelPickerView(c *ui.Context) {
	t := c.Theme()
	groups := w.modelGroups()
	if len(groups) == 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if w.checkingModels() {
				ui.Spinner(c).Size(14, 14)
				ui.Text(c, "正在检测可用模型…").TextColor(t.TextMuted)
				return
			}
			ui.Text(c, "暂无可用模型").TextColor(t.TextMuted)
			footerButton(c.Key("configure-models"), "前往设置", settingsIcon, false).OnClick(w.openSettings)
		})
		return
	}
	p, ready := w.pickerPreferred(), w.modelReady()
	busy := w.homeTask.busy() || w.modelTask.busy()
	selected := &w.pickerValue
	sel := ui.SelectBase(c.Key("model-picker"), selected)
	trigger := sel.Trigger.Label("首选模型").FillWidth().MaxWidth(412).MinWidth(0).Gap(9).
		Disabled(busy).Padding(9, 13).Radius(10).Background(t.Surface).Border(1, t.Border)
	if trigger.Hovered() || trigger.Focused() || sel.Open() {
		trigger.BorderColor(t.Accent)
	}
	trigger.Children(func() {
		if ready {
			connectionDot(c)
			name := modelOption{choice: p}.String()
			ui.Text(c, name).SingleLine().Grow(1).MinWidth(0).Tooltip(name)
			label := sourceTitle(p)
			if p.Protocol != magpieProtocol && p.Protocol != chatGPTProtocol {
				label = "自定义 API"
			}
			ui.Text(c, label).SingleLine().TextColor(t.TextMuted).FontSize(12)
		} else {
			ui.Text(c, "选择可用模型").Grow(1).TextColor(t.TextMuted)
		}
		ui.Icon(c, pickerChevron).Size(15, 15)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Width(trigger.Bounds().W).MaxHeight(248).Padding(4).Radius(10).Background(t.Background).Border(1, t.Border)
		ui.Scroll(c).Scrollbars(false).FillWidth().Shrink(1).Children(func() {
			for _, group := range groups {
				ui.Text(c, group.label).Padding(8, 10, 4).SingleLine().FontSize(12).Bold().TextColor(t.TextMuted).Tooltip(group.label)
				for _, option := range group.options {
					v := option.choice
					item := sel.Item(option).Label(group.label+" · "+v.Model).FillWidth().Gap(8).Padding(7, 10).Radius(6)
					if item.Highlighted() {
						item.Background(t.Accent).TextColor(t.AccentText)
					} else if ready && p == v {
						item.Background(t.Surface)
					}
					item.Children(func() {
						label := option.String()
						ui.Text(c, label).SingleLine().MinWidth(0).Grow(1).Tooltip(label)
						if ready && p == v {
							ui.Icon(c, checkIcon).Size(16, 16)
						}
					})
				}
			}
		})
	})
	if trigger.Changed() {
		w.chooseModel(*selected)
	} else if !busy && !sel.Open() {
		// Settings and the toolbar can also change the active model.
		*selected = modelOption{}
		if ready {
			*selected = modelOption{p, p}
		}
	}
}
