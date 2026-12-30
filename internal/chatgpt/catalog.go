package chatgpt

import (
	"errors"
	"regexp"
	"slices"

	"github.com/ZhuYanTech/CS-Manager/internal/localmodel"
)

type Catalog struct {
	Plan   string
	Models []Model
	Limits []Limit
}

type Model struct {
	ID            string
	Default       bool
	Efforts       []string
	DefaultEffort string
}

type Limit struct {
	Minutes     int
	UsedPercent int
	ResetsAt    int64
}

// Plan names and reasoning efforts are extensible protocol values. Never
// display arbitrary account metadata or forward free text as a setting.
var optionName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func readPlan(c rpcClient) (string, error) {
	var response struct {
		Account *struct{ Type, PlanType string }
	}
	if err := c.call("account/read", map[string]bool{"refreshToken": false}, &response); err != nil {
		return "", errors.New("无法读取 ChatGPT 登录状态，请更新应用后重试。")
	}
	if response.Account == nil {
		return "", errors.New("请在本机 Codex 中使用 ChatGPT 账号登录后刷新。")
	}
	if response.Account.Type != "chatgpt" {
		return "", errors.New("当前登录方式不支持订阅，请使用 ChatGPT 账号登录后刷新。")
	}
	plan := response.Account.PlanType
	if !optionName.MatchString(plan) {
		plan = "unknown"
	}
	return plan, nil
}

func readCatalog(c rpcClient) (Catalog, error) {
	plan, err := readPlan(c)
	if err != nil {
		return Catalog{}, err
	}
	models, err := readModels(c)
	if err != nil {
		return Catalog{}, err
	}
	return Catalog{Plan: plan, Models: models, Limits: readLimits(c)}, nil
}

func readModels(c rpcClient) ([]Model, error) {
	const pageSize, maxPages, maxEfforts = 100, 10, 32
	params := map[string]any{"limit": pageSize, "includeHidden": false, "modelProvider": "openai"}
	seen := make(map[string]bool)
	cursors := make(map[string]bool)
	var models []Model
	for {
		var page struct {
			Data []struct {
				ID, DefaultReasoningEffort string
				Hidden, IsDefault          bool
				SupportedReasoningEfforts  []struct{ ReasoningEffort string }
			}
			NextCursor string
		}
		if err := c.call("model/list", params, &page); err != nil || page.Data == nil || len(page.Data) > pageSize {
			return nil, errors.New("无法读取 ChatGPT 模型目录，请刷新重试。")
		}
		for _, item := range page.Data {
			if item.Hidden || seen[item.ID] || !localmodel.ValidID(item.ID) {
				continue
			}
			seen[item.ID] = true
			m := Model{ID: item.ID, Default: item.IsDefault}
			for _, entry := range item.SupportedReasoningEfforts {
				e := entry.ReasoningEffort
				if len(m.Efforts) == maxEfforts {
					break
				}
				if optionName.MatchString(e) && !slices.Contains(m.Efforts, e) {
					m.Efforts = append(m.Efforts, e)
				}
			}
			if slices.Contains(m.Efforts, item.DefaultReasoningEffort) {
				m.DefaultEffort = item.DefaultReasoningEffort
			}
			models = append(models, m)
		}
		cursor := page.NextCursor
		if cursor == "" {
			break
		}
		if len(cursors)+1 >= maxPages || len(cursor) > 4096 || cursors[cursor] {
			return nil, errors.New("ChatGPT 模型目录分页异常，请刷新重试。")
		}
		cursors[cursor] = true
		params["cursor"] = cursor
	}
	if len(models) == 0 {
		return nil, errors.New("当前 ChatGPT 账号没有可见模型。")
	}
	return models, nil
}

// Quota details may be absent even when the catalog is usable. A missing
// usedPercent must not be interpreted as an unused allowance.
func readLimits(c rpcClient) []Limit {
	type window struct {
		WindowDurationMins int
		UsedPercent        *int
		ResetsAt           int64
	}
	var response struct {
		RateLimits struct{ Primary, Secondary *window }
	}
	if err := c.call("account/rateLimits/read", struct{}{}, &response); err != nil {
		return nil
	}
	var limits []Limit
	for _, w := range []*window{response.RateLimits.Primary, response.RateLimits.Secondary} {
		if w == nil || w.UsedPercent == nil || *w.UsedPercent < 0 || *w.UsedPercent > 100 || w.WindowDurationMins <= 0 {
			continue
		}
		limits = append(limits, Limit{Minutes: w.WindowDurationMins, UsedPercent: *w.UsedPercent, ResetsAt: w.ResetsAt})
	}
	return limits
}
