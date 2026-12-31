package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

type subscriptionSource struct {
	checkedAt time.Time
	elapsed   time.Duration
	scan      func(context.Context) (chatgpt.Catalog, error)

	task          activity
	cancel        context.CancelFunc
	catalog       chatgpt.Catalog
	model, effort string
}

func (w *window) showSubscription() bool {
	return w.subscription != nil && w.sourceTab == chatGPTTab
}

func (s *subscriptionSource) current() chatgpt.Model {
	for _, m := range s.catalog.Models {
		if m.ID == s.model {
			return m
		}
	}
	return chatgpt.Model{}
}

func (s *subscriptionSource) selectModel(id, effort string) {
	s.model = id
	m := s.current()
	if m.ID == "" && len(s.catalog.Models) > 0 {
		m = s.catalog.Models[0]
		for _, v := range s.catalog.Models {
			if v.Default {
				m = v
				break
			}
		}
		s.model, effort = m.ID, ""
	}
	if !slices.Contains(m.Efforts, effort) {
		effort = m.DefaultEffort
	}
	s.effort = effort
	if m.ID != "" {
		s.task = activity{}
		if id != "" && id != s.model {
			s.task.notice = "原模型不在当前目录中，请重新选择。"
		}
	}
}

func (w *window) refreshSubscription(initial bool) {
	s := w.subscription
	if s == nil || s.task.busy() {
		return
	}
	if initial {
		for _, p := range w.library.items {
			if p.Protocol == chatGPTProtocol {
				s.model, s.effort = p.Model, p.Effort
				break
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.elapsed = 0
	s.catalog = chatgpt.Catalog{}
	w.job(&s.task, reading, "正在检查本机 ChatGPT 登录和模型目录…", func() (func(), error) {
		defer cancel()
		start := time.Now()
		catalog, err := s.scan(ctx)
		elapsed := catalogLatency(time.Since(start))
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil && len(catalog.Models) == 0 {
			err = errors.New("当前账号没有可用模型。")
		}
		if errors.Is(err, context.Canceled) {
			return func() { s.cancel = nil; s.task.notice = "已取消检测。" }, nil
		}
		return func() {
			s.cancel = nil
			if err == nil {
				s.catalog, s.elapsed, s.checkedAt = catalog, elapsed, time.Now()
				s.selectModel(s.model, s.effort)
				// Never replace a form the user has already opened.
				if initial && w.page != modelsPage && w.library.loadErr == nil && w.sourceTab == libraryTab &&
					(len(w.library.items) == 0 || w.library.items[0].Protocol == chatGPTProtocol) {
					w.sourceTab = chatGPTTab
				}
			}
		}, err
	})
}

func withoutSource(items []modelPrefs, protocol string) []modelPrefs {
	return slices.DeleteFunc(slices.Clone(items), func(p modelPrefs) bool { return p.Protocol == protocol })
}

func (s *subscriptionSource) preference() modelPrefs {
	return modelPrefs{Protocol: chatGPTProtocol, Model: s.model, Effort: s.effort}
}

func (w *window) preferSubscription() {
	s := w.subscription
	if !s.task.busy() && s.current().ID != "" {
		w.preferSource(s.preference(), localmodel.APIKey{}, &s.task)
	}
}

func (w *window) preferSource(p modelPrefs, key localmodel.APIKey, status *activity) {
	m := &w.library
	if m.loadErr != nil || w.modelTask.busy() || status.busy() {
		return
	}
	if _, err := p.normalized(); err != nil {
		*status = activity{failed: true, notice: err.Error()}
		return
	}
	next := append([]modelPrefs{p}, withoutSource(m.items, p.Protocol)...)
	file := m.file
	w.job(&w.modelTask, changing, "正在保存首选模型…", func() (func(), error) {
		if err := saveModels(file, next); err != nil {
			return func() { *status = activity{failed: true, notice: fmt.Sprintf("保存失败。%v", err)} }, nil
		}
		return func() {
			if e := m.edit; e != nil {
				if e.index >= 0 {
					e.index = slices.Index(next, m.items[e.index])
				} else if e.Model == "" && e.key.Value == "" && len(e.ids) == 0 && e.modelPrefs == defaultModel() {
					m.edit = nil
				}
			}
			w.retainKeys(next)
			w.rememberKey(p, key)
			m.items = next
			w.modelAnchor = 0
			w.applyPreferred()
			w.toast = "已设为首选模型"
		}, nil
	})
}
