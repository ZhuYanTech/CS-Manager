package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZhuYanTech/CS-Manager/internal/chatgpt"
	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
	"github.com/egoist/mygo/ui"
)

func subscriptionFixture() chatgpt.Catalog {
	return chatgpt.Catalog{
		Plan: "pro",
		Models: []chatgpt.Model{
			{ID: "gpt-test", Efforts: []string{"low", "high"}, DefaultEffort: "low"},
			{ID: "gpt-main", Default: true, Efforts: []string{"low", "medium", "high"}, DefaultEffort: "medium"},
		},
		Limits: []chatgpt.Limit{{Minutes: 300, UsedPercent: 15, ResetsAt: 1800000000}, {Minutes: 10080, UsedPercent: 100, ResetsAt: 1800100000}},
	}
}

func newSubscriptionWindow(t *testing.T) (*window, func()) {
	t.Helper()
	queue := make(chan func(), 2)
	w := &window{
		page: homePage, library: loadModels(filepath.Join(t.TempDir(), "models.json")),
		post:         func(fn func()) { queue <- fn },
		subscription: &subscriptionSource{scan: func(context.Context) (chatgpt.Catalog, error) { return subscriptionFixture(), nil }},
	}
	return w, func() {
		t.Helper()
		select {
		case fn := <-queue:
			fn()
		case <-time.After(4 * time.Second):
			t.Fatal("model job did not complete")
		}
	}
}

func TestSubscriptionModelSelection(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	s := w.subscription
	w.refreshSubscription(true)
	finish()
	if !w.showSubscription() || s.model != "gpt-main" || s.effort != "medium" {
		t.Fatal(s)
	}
	w.page = modelsPage
	tt := ui.NewTester(w.view, 690, 448)
	if !tt.HasText("5 小时 · 剩余 85%") || !tt.HasText("7 天 · 剩余 0%") {
		t.Fatal(tt.Texts())
	}
	assertNoChat(t, tt)
	for _, name := range []string{"测试连接", "设为首选"} {
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Offscreen || b.Bounds.Y+b.Bounds.H > 448 {
			t.Errorf("button out of bounds %s %v", name, b.Bounds)
		}
	}
	if err := tt.Click("gpt-main"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("gpt-test"); err != nil || s.model != "gpt-test" || s.effort != "low" {
		t.Fatal(err, s.model, s.effort, tt.Texts())
	}
	if err := tt.Click("低"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("高"); err != nil || s.effort != "high" {
		t.Fatal(err, s.effort, tt.Texts())
	}

	scans := 0
	s.scan = func(context.Context) (chatgpt.Catalog, error) {
		scans++
		catalog := subscriptionFixture()
		catalog.Limits[0].UsedPercent = 21
		return catalog, nil
	}
	clickControl(t, tt, ui.RoleButton, "测试连接")
	if w.confirm != "" || !s.task.busy() || w.blocksClose() {
		t.Fatal("test should start a read-only lookup immediately")
	}
	w.refreshSubscription(false) // repeated requests while busy must coalesce
	finish()
	tt.Frame()
	assertCatalogStatus(t, tt, s.elapsed)
	if scans != 1 || s.task.failed || s.task.busy() || s.model != "gpt-test" || s.effort != "high" || !tt.HasText("5 小时 · 剩余 79%") {
		t.Fatal("lookup failed to refresh the catalog while keeping the selection", tt.Texts())
	}
	assertNoChat(t, tt)
	clickControl(t, tt, ui.RoleButton, "设为首选")
	finish()
	tt.Frame()
	got := loadModels(w.library.file)
	if got.loadErr != nil || !slices.Equal(got.items, []modelPrefs{s.preference()}) || got.edit != nil {
		t.Fatal(got)
	}
	data, _ := os.ReadFile(w.library.file)
	if strings.Contains(string(data), "pro") || strings.Contains(string(data), "1800000000") {
		t.Fatal("saved account or quota")
	}
	if err := tt.Click("模型库"); err != nil || w.showSubscription() {
		t.Fatal(err, tt.Texts())
	}
	assertNoChat(t, tt)
	if tt.HasText("用于自定义模式") != (runtime.GOOS == "darwin") || w.trayMenu(func() {}).ItemByID("copy") == nil {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, ui.RoleButton, "复制模型 ID")
	if tt.Clipboard() != "gpt-test" {
		t.Fatal(tt.Clipboard())
	}
	clickControl(t, tt, ui.RoleButton, "添加模型")
	if w.library.edit.Protocol != localmodel.OpenAI {
		t.Fatal("subscription became a local API")
	}
	clickControl(t, tt, ui.RoleButton, "取消")
	clickControl(t, tt, ui.RoleButton, "移除订阅模型")
	clickControl(t, tt, ui.RoleButton, "确认移除")
	finish()
	tt.Frame()
	if len(loadModels(w.library.file).items) != 0 || !tt.HasText("获取模型") {
		t.Fatal(tt.Texts())
	}
}

func TestSubscriptionDraftAndRecovery(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	original := modelPrefs{Base: "http://127.0.0.1:9001/v1", Protocol: localmodel.OpenAI, Model: "alpha"}
	w.library.items = []modelPrefs{original}
	w.library.begin(0)
	draft := w.library.edit
	draft.key.Value = "local-only"
	draft.Model = "beta"
	w.page = modelsPage
	w.refreshSubscription(true)
	finish()
	s := w.subscription
	tt := ui.NewTester(w.view, 780, 590)
	tt.SetDark(true)
	if err := tt.Click("ChatGPT"); err != nil || !w.showSubscription() {
		t.Fatal(err, tt.Texts())
	}
	clickControl(t, tt, ui.RoleButton, "设为首选")
	finish()
	tt.Frame()
	s.selectModel("gpt-test", "low")
	tt.Frame()
	clickControl(t, tt, ui.RoleButton, "设为首选")
	finish()
	tt.Frame()
	got := loadModels(w.library.file)
	if !slices.Equal(got.items, []modelPrefs{s.preference(), original}) || draft.index != 1 || draft.key.Value != "local-only" || draft.Model != "beta" {
		t.Fatal("pin lost draft or duplicated subscription", got)
	}
	s.scan = func(context.Context) (chatgpt.Catalog, error) {
		return chatgpt.Catalog{}, errors.New("已退出登录")
	}
	clickControl(t, tt, ui.RoleButton, "测试连接")
	finish()
	tt.Frame()
	if !tt.HasText("已退出登录") || tt.HasText("5 小时 · 剩余") || s.current().ID != "" || !s.task.failed || s.elapsed != 0 {
		t.Fatal("stale catalog", tt.Texts())
	}
	if err := tt.Click("模型库"); err != nil || w.library.edit != draft {
		t.Fatal(err)
	}
	clickControl(t, tt, ui.RoleButton, "保存模型")
	finish()
	if got := loadModels(w.library.file); got.items[1].Model != "beta" || got.items[0].Model != "gpt-test" {
		t.Fatal(got)
	}
}

func TestCancelSubscriptionLookup(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	w.refreshSubscription(true)
	finish()
	s := w.subscription
	s.scan = func(ctx context.Context) (chatgpt.Catalog, error) {
		<-ctx.Done()
		return chatgpt.Catalog{}, ctx.Err()
	}
	w.page = modelsPage
	tt := ui.NewTester(w.view, 780, 590)
	clickControl(t, tt, ui.RoleButton, "测试连接")
	if s.cancel == nil || !s.task.busy() {
		t.Fatal("no running lookup")
	}
	clickControl(t, tt, ui.RoleButton, "取消")
	finish()
	tt.Frame()
	if s.task.busy() || s.cancel != nil || w.confirm != "" || s.elapsed != 0 || s.task.failed || !tt.HasText("已取消检测") {
		t.Fatal("cancel did not clear lookup state", tt.Texts())
	}
	assertNoChat(t, tt)
}

func TestInvalidSubscriptionPrefs(t *testing.T) {
	for _, p := range []modelPrefs{
		{Protocol: chatGPTProtocol, Base: "http://localhost:3425", Model: "test"},
		{Protocol: chatGPTProtocol, Model: "bad id"},
		{Protocol: chatGPTProtocol, Model: "test", Effort: "bad effort"},
		{Protocol: localmodel.OpenAI, Base: "http://localhost:3425", Model: "test", Effort: "high"},
	} {
		if _, err := p.normalized(); err == nil {
			t.Fatal("accepted invalid preference", p)
		}
	}
}

func TestSubscriptionRestoresSavedChoice(t *testing.T) {
	w, finish := newSubscriptionWindow(t)
	want := modelPrefs{Protocol: chatGPTProtocol, Model: "gpt-test", Effort: "high"}
	if err := saveModels(w.library.file, []modelPrefs{want}); err != nil {
		t.Fatal(err)
	}
	w.library = loadModels(w.library.file)
	w.refreshSubscription(true)
	finish()
	s := w.subscription
	if s.preference() != want || !w.showSubscription() {
		t.Fatal("saved model not restored")
	}
	s.scan = func(context.Context) (chatgpt.Catalog, error) {
		c := subscriptionFixture()
		c.Plan = "prolite"
		c.Models = c.Models[1:]
		return c, nil
	}
	w.refreshSubscription(false)
	finish()
	if s.model != "gpt-main" || s.effort != "medium" || s.task.notice == "" || s.planLabel() != "Pro Lite" || w.library.items[0] != want {
		t.Fatal("missing saved model should fall back only in the picker", s)
	}
}
