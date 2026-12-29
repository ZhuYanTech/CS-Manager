package chatgpt

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type catalogRPC func(string, any) string

func (f catalogRPC) call(method string, params, result any) error {
	raw := f(method, params)
	if raw == "" {
		return errors.New("private server details")
	}
	return json.Unmarshal([]byte(raw), result)
}

func TestCatalog(t *testing.T) {
	var calls []string
	c := catalogRPC(func(method string, params any) string {
		calls = append(calls, method)
		switch method {
		case "account/read":
			if !reflect.DeepEqual(params, map[string]bool{"refreshToken": false}) {
				t.Fatal(params)
			}
			return `{"account":{"type":"chatgpt","planType":"pro","email":"unused@example.org"}}`
		case "model/list":
			p := params.(map[string]any)
			if p["includeHidden"] != false || p["limit"] != 100 || p["modelProvider"] != "openai" {
				t.Fatal(p)
			}
			if len(calls) == 2 && p["cursor"] == nil {
				return `{"data":[
					{"id":"hidden","hidden":true},
					{"id":"bad id"},
					{"id":"a","isDefault":true,"defaultReasoningEffort":"high","supportedReasoningEfforts":[
						{"reasoningEffort":"high"},{"reasoningEffort":"max"},
						{"reasoningEffort":"high"},{"reasoningEffort":"\nbad"}
					]}],"nextCursor":"p2"}`
			}
			if len(calls) != 3 || p["cursor"] != "p2" {
				t.Fatal(p)
			}
			return `{"data":[{"id":"a"},{"id":"b","defaultReasoningEffort":"unsupported"}],"nextCursor":null}`
		case "account/rateLimits/read":
			return `{"rateLimits":{"primary":{"windowDurationMins":300,"usedPercent":0,"resetsAt":1798512345},
				"secondary":{"windowDurationMins":10080,"usedPercent":82,"resetsAt":null}}}`
		default:
			t.Fatal(method)
			return ""
		}
	})
	got, err := readCatalog(c)
	want := Catalog{
		Plan:   "pro",
		Models: []Model{{ID: "a", Default: true, Efforts: []string{"high", "max"}, DefaultEffort: "high"}, {ID: "b"}},
		Limits: []Limit{{Minutes: 300, UsedPercent: 0, ResetsAt: 1798512345}, {Minutes: 10080, UsedPercent: 82}},
	}
	if err != nil || !reflect.DeepEqual(got, want) || len(calls) != 4 {
		t.Fatalf("catalog = %+v, calls = %v, err = %v", got, calls, err)
	}
}

func TestCatalogRequiresChatGPTAccount(t *testing.T) {
	for _, raw := range []string{"", `{"account":null}`, `{"account":{"type":"apiKey"}}`, `{"account":{"type":"other"}}`} {
		_, err := readCatalog(catalogRPC(func(method string, _ any) string {
			if method != "account/read" {
				t.Fatalf("unexpected %s", method)
			}
			return raw
		}))
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("account %q: %v", raw, err)
		}
	}
}

func TestCatalogLimitsOptional(t *testing.T) {
	for _, raw := range []string{"", `{"rateLimits":null}`, `{"rateLimits":{
		"primary":{"usedPercent":200,"windowDurationMins":300},"secondary":{"windowDurationMins":10080}}}`} {
		catalog, err := readCatalog(catalogRPC(func(method string, _ any) string {
			switch method {
			case "account/read":
				return `{"account":{"type":"chatgpt","planType":"unexpected text"}}`
			case "model/list":
				return `{"data":[{"id":"gpt-test"}]}`
			case "account/rateLimits/read":
				return raw
			default:
				t.Fatal(method)
				return ""
			}
		}))
		if err != nil || len(catalog.Limits) != 0 || len(catalog.Models) != 1 || catalog.Plan != "unknown" {
			t.Fatalf("catalog = %+v, err = %v", catalog, err)
		}
	}
}

func TestCatalogRejectsPartialOrUnboundedLists(t *testing.T) {
	for _, raw := range []string{
		"", `{"data":[]}`, `{"data":[{"id":"bad id"}]}`,
		`{"data":[{"id":"a"}],"nextCursor":"cycle"}`,
		`{"data":[{"id":"a"}],"nextCursor":"cursor-%d"}`,
		`{"data":[` + strings.Repeat(`{"id":"a"},`, 100) + `{"id":"z"}]}`,
	} {
		n := 0
		models, err := readModels(catalogRPC(func(method string, _ any) string {
			n++
			if n > 10 || method != "model/list" {
				t.Fatalf("unexpected %s call %d", method, n)
			}
			if strings.Contains(raw, "%d") {
				return fmt.Sprintf(raw, n)
			}
			return raw
		}))
		if err == nil || models != nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("got %v, %v", models, err)
		}
	}
}
