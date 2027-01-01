package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestShortlistRenderDetailedStructuredPicks(t *testing.T) {
	s := shortlist{
		Items: []catalogCandidate{{
			SKU:            "SKU-ANC",
			Name:           "降噪耳机",
			Price:          399,
			Available:      4,
			Warehouse:      "上海仓",
			Subtitle:       "通勤降噪",
			Specs:          []string{"ANC", "40h 续航"},
			WarrantyPolicy: "一年质保",
			ImageURL:       "/products/sku-anc-pro.jpg",
		}},
		MinAvailable: 1,
	}
	text, status, picks := s.renderDetailed(`{"picks":[{"sku":"SKU-ANC","reason":"主动降噪适合通勤","tradeoff":"售价接近预算上限"}]}`, false)
	if status != "recommended" || !strings.Contains(text, "SKU-ANC") {
		t.Fatalf("renderDetailed text=%q status=%q", text, status)
	}
	if len(picks) != 1 {
		t.Fatalf("picks len = %d, want 1", len(picks))
	}
	p := picks[0]
	if p.SKU != "SKU-ANC" || p.Name != "降噪耳机" || p.PriceCNY != 399 || p.Available != 4 ||
		p.Warehouse != "上海仓" || p.Subtitle != "通勤降噪" || p.WarrantyPolicy != "一年质保" ||
		p.ImageURL != "/products/sku-anc-pro.jpg" || len(p.Specs) != 2 ||
		p.Reason != "主动降噪适合通勤" || p.Tradeoff != "售价接近预算上限" {
		t.Fatalf("unexpected pick: %+v", p)
	}
	// Invalid drafts must not leak picks.
	if _, st, bad := s.renderDetailed(`{"picks":[{"sku":"SKU-ANC","reason":"only ¥5","tradeoff":"x"}]}`, false); st != "invalid" || len(bad) != 0 {
		t.Fatalf("invalid draft produced picks: %s %+v", st, bad)
	}
}

func TestRecommendationMetadataPurchaseSpecAndPicksPersist(t *testing.T) {
	query := MustNewTool("query_product_catalog", "read", func(context.Context, struct {
		Recommend    bool     `json:"recommend"`
		Keyword      string   `json:"keyword"`
		MaxPriceCNY  *float64 `json:"max_price_cny"`
		MinAvailable int      `json:"min_available"`
	}) (map[string]any, error) {
		return map[string]any{"items": []any{map[string]any{
			"sku":             "SKU-ANC",
			"item_name":       "降噪耳机",
			"price_cny":       399.0,
			"available":       4.0,
			"warehouse":       "上海仓",
			"subtitle":        "通勤降噪",
			"specs":           []any{"ANC", "40h 续航"},
			"warranty_policy": "一年质保",
			"image_url":       "/products/sku-anc-pro.jpg",
		}}}, nil
	})
	const draft = `{"picks":[{"sku":"SKU-ANC","reason":"主动降噪适合通勤","tradeoff":"售价接近预算上限"}]}`
	llm := &fakeADKModel{name: "recommendation-card", steps: []fakeADKStep{
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			call := &genai.FunctionCall{ID: "c1", Name: "query_product_catalog", Args: map[string]any{
				"recommend": true, "keyword": "耳机", "max_price_cny": 500.0, "min_available": 2.0,
			}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft, genai.RoleModel), TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText("一般 24 小时内发货。", genai.RoleModel), TurnComplete: true}}, nil
		},
	}}
	store := &guardStore{}
	eng := NewEngine(mustTestRouter(t, llm, nil, nil), store)
	eng.RegisterTool(query)
	eng.Configure(EngineOptions{ADKSessionService: session.InMemoryService()})

	wsID, convID := uuid.New(), uuid.New()
	runTurn := func(msg string) string {
		var out strings.Builder
		for ev, err := range eng.RunStream(t.Context(), RunInput{
			WorkspaceID: wsID, ConversationID: convID, ActiveADKSessionID: convID.String(), UserMessage: msg,
		}) {
			if err != nil {
				t.Fatalf("stream error for %q: %v", msg, err)
			}
			if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
				out.WriteString(tc.Delta)
			}
		}
		return out.String()
	}

	runTurn("想买耳机，预算 500，要 2 台")
	rawMeta, err := json.Marshal(store.metadata)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatal(err)
	}
	rec, ok := meta["recommendation"].(map[string]any)
	if !ok {
		t.Fatalf("missing recommendation metadata: %s", rawMeta)
	}
	if rec["status"] != "recommended" {
		t.Fatalf("recommendation status: %v", rec["status"])
	}
	picks, _ := rec["picks"].([]any)
	if len(picks) != 1 {
		t.Fatalf("recommendation picks: %#v", rec["picks"])
	}
	pick, _ := picks[0].(map[string]any)
	for key, want := range map[string]any{
		"sku": "SKU-ANC", "name": "降噪耳机", "price_cny": 399.0, "available": 4.0,
		"warehouse": "上海仓", "subtitle": "通勤降噪", "warranty_policy": "一年质保",
		"image_url": "/products/sku-anc-pro.jpg", "reason": "主动降噪适合通勤", "tradeoff": "售价接近预算上限",
	} {
		if got := pick[key]; got != want {
			t.Errorf("pick[%s] = %#v, want %#v", key, got, want)
		}
	}
	if specs, _ := pick["specs"].([]any); len(specs) != 2 || specs[0] != "ANC" {
		t.Errorf("pick specs: %#v", pick["specs"])
	}
	for _, spec := range []map[string]any{
		rec["purchase_spec"].(map[string]any),
		meta["purchase_spec"].(map[string]any),
	} {
		if spec["keyword"] != "耳机" || spec["max_price_cny"] != 500.0 || spec["min_available"] != 2.0 || spec["budget_mode"] != "max" {
			t.Errorf("purchase spec summary: %#v", spec)
		}
	}
	if actions, _ := rec["quick_actions"].([]any); len(actions) != 0 {
		t.Errorf("recommended should not emit quick actions: %#v", rec["quick_actions"])
	}

	// A plain follow-up reply keeps the active constraints summary without a recommendation object.
	runTurn("一般多久发货？")
	rawMeta, _ = json.Marshal(store.metadata)
	meta = nil
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		t.Fatal(err)
	}
	if _, hasRec := meta["recommendation"]; hasRec {
		t.Errorf("plain reply should omit recommendation: %s", rawMeta)
	}
	if spec, ok := meta["purchase_spec"].(map[string]any); !ok || spec["keyword"] != "耳机" || spec["min_available"] != 2.0 {
		t.Fatalf("plain reply purchase_spec: %s", rawMeta)
	}
}

func TestNoMatchQuickActionsLocalizedAndBounded(t *testing.T) {
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"recommend":      true,
		"keyword":        "耳机",
		"max_total_cny":  400.0,
		"min_available":  2.0,
		"use_cases":      []any{"通勤"},
		"brand_excluded": []any{"Apple"},
	}, "想买通勤用的耳机，总共 400，两台，不要 Apple")

	zh := buildRecommendationMetadata("no_match", nil, c, false)
	if zh.Status != "no_match" || len(zh.Picks) != 0 || len(zh.QuickActions) == 0 || len(zh.QuickActions) > 4 {
		t.Fatalf("zh no_match metadata: %+v", zh)
	}
	kinds := map[string]recommendationQuickAction{}
	for _, a := range zh.QuickActions {
		kinds[a.Kind] = a
		if a.Label == "" || a.Message == "" || !cjkRune.MatchString(a.Label) || !cjkRune.MatchString(a.Message) {
			t.Errorf("zh quick action not localized: %+v", a)
		}
	}
	budget, ok := kinds["relax_budget"]
	if !ok || budget.SuggestedMaxTotalCNY == nil || *budget.SuggestedMaxTotalCNY != 600 {
		t.Errorf("zh relax_budget: %+v", budget)
	}
	if _, ok := kinds["remove_keyword"]; !ok {
		t.Error("missing remove_keyword")
	}
	if _, ok := kinds["remove_use_cases"]; !ok {
		t.Error("missing remove_use_cases")
	}
	stock, ok := kinds["reduce_min_available"]
	if !ok || stock.SuggestedMinAvailable == nil || *stock.SuggestedMinAvailable != 1 {
		t.Errorf("zh reduce_min_available: %+v", stock)
	}

	en := buildRecommendationMetadata("no_match", nil, c, true)
	for _, a := range en.QuickActions {
		if a.Label == "" || a.Message == "" || cjkRune.MatchString(a.Label) || cjkRune.MatchString(a.Message) {
			t.Errorf("en quick action not localized: %+v", a)
		}
	}
	if len(en.QuickActions) != len(zh.QuickActions) {
		t.Errorf("quick action count differs: en=%d zh=%d", len(en.QuickActions), len(zh.QuickActions))
	}

	for _, status := range []string{"invalid", "unavailable"} {
		meta := buildRecommendationMetadata(status, nil, c, false)
		if len(meta.QuickActions) != 0 {
			t.Errorf("%s should not offer relax actions: %+v", status, meta.QuickActions)
		}
	}
}

func TestPurchaseSpecMetadataSummary(t *testing.T) {
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"recommend":       true,
		"keyword":         "显示器",
		"budget_mode":     "range",
		"min_total_cny":   900.0,
		"max_total_cny":   1500.0,
		"min_available":   2.0,
		"use_cases":       []any{"办公"},
		"brand_preferred": []any{"Dell"},
		"brand_excluded":  []any{"Apple"},
	}, "900 到 1500 买两台显示器办公用，优先 Dell，不要 Apple")
	summary := c.metadataSummary()
	for key, want := range map[string]any{
		"keyword": "显示器", "budget_mode": "range", "min_available": 2,
		"min_total_cny": 900.0, "max_total_cny": 1500.0,
	} {
		if summary[key] != want {
			t.Errorf("summary[%s] = %#v, want %#v", key, summary[key], want)
		}
	}
	if summary["min_price_cny"] != 450.0 || summary["max_price_cny"] != 750.0 {
		t.Errorf("effective price bounds: %#v", summary)
	}
	if uc, _ := summary["use_cases"].([]string); len(uc) != 1 || uc[0] != "办公" {
		t.Errorf("use_cases: %#v", summary["use_cases"])
	}
	if ex, _ := summary["excluded_brands"].([]string); len(ex) != 1 || ex[0] != "Apple" {
		t.Errorf("excluded_brands: %#v", summary["excluded_brands"])
	}
	if pref, _ := summary["preferred_brands"].([]string); len(pref) != 1 || pref[0] != "Dell" {
		t.Errorf("preferred_brands: %#v", summary["preferred_brands"])
	}
	if empty := (recommendationConstraints{}).metadataSummary(); empty != nil {
		t.Errorf("empty constraints should omit purchase spec: %#v", empty)
	}
}
