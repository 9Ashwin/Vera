package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestRecommendationConstraintsMergeAndSource(t *testing.T) {
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"recommend":     true,
		"keyword":       "monitor",
		"max_price_cny": 500.0,
		"min_available": 2.0,
	}, "想买显示器，预算 500，要 2 台")
	if c.Keyword == nil || *c.Keyword != "monitor" || c.MaxPriceCNY == nil || *c.MaxPriceCNY != 500 || c.MinAvailable == nil || *c.MinAvailable != 2 {
		t.Fatalf("initial constraints: %+v", c)
	}
	if c.Sources["keyword"] != "想买显示器，预算 500，要 2 台" {
		t.Fatalf("keyword source: %+v", c.Sources)
	}

	// A follow-up that only revises the budget must keep keyword and quantity.
	c.applyArgs(map[string]any{"recommend": true, "max_price_cny": 300.0}, "预算降到 300")
	if c.Keyword == nil || *c.Keyword != "monitor" || c.MinAvailable == nil || *c.MinAvailable != 2 {
		t.Fatalf("follow-up lost constraints: %+v", c)
	}
	if c.MaxPriceCNY == nil || *c.MaxPriceCNY != 300 || c.Sources["max_price_cny"] != "预算降到 300" {
		t.Fatalf("budget update/source: %+v %+v", c, c.Sources)
	}
	if c.Sources["keyword"] != "想买显示器，预算 500，要 2 台" {
		t.Fatalf("unchanged constraint source should stay original: %+v", c.Sources)
	}

	// Re-stating the same value must not overwrite the original source utterance.
	c.applyArgs(map[string]any{"recommend": true, "max_price_cny": 300.0}, "随便看看")
	if c.Sources["max_price_cny"] != "预算降到 300" {
		t.Fatalf("same value changed source: %+v", c.Sources)
	}

	// Explicit clear semantics.
	c.applyArgs(map[string]any{"keyword": ""}, "不再限定品类")
	if c.Keyword != nil {
		t.Fatalf("empty keyword did not clear: %+v", c.Keyword)
	}
	c.applyArgs(map[string]any{"max_price_cny": nil}, "不限预算")
	if c.MaxPriceCNY != nil {
		t.Fatalf("null max price did not clear: %+v", c.MaxPriceCNY)
	}

	// Total budget ceiling combines with quantity.
	var total recommendationConstraints
	total.applyArgs(map[string]any{"max_total_cny": 398.0, "min_available": 2.0}, "总共 398 买两台")
	if got := total.effectiveMaxPrice(); got == nil || *got != 199 {
		t.Fatalf("effective total ceiling: %v", got)
	}
}

func TestRecommendationConstraintsFilterResult(t *testing.T) {
	items := []map[string]any{
		{"sku": "SKU-A", "item_name": "Alpha Monitor", "price_cny": 500.0, "available": 3.0},
		{"sku": "SKU-B", "item_name": "Beta Monitor", "price_cny": 300.0, "available": 2.0},
		{"sku": "SKU-C", "item_name": "Gamma Keyboard", "price_cny": 100.0, "available": 5.0},
		{"sku": "SKU-D", "item_name": "Delta Monitor", "price_cny": 280.0, "available": 1.0},
	}
	result := map[string]any{"items": items, "total": 4, "min_available": 1.0, "max_price_cny": 500.0}
	var c recommendationConstraints
	c.applyArgs(map[string]any{"keyword": "monitor", "max_price_cny": 300.0, "min_available": 2.0}, "预算 300 买 2 台显示器")
	out := c.filterResult(result)
	filtered, ok := out["items"].([]map[string]any)
	if !ok || len(filtered) != 1 || filtered[0]["sku"] != "SKU-B" {
		t.Fatalf("filtered items: %#v", out["items"])
	}
	if out["total"] != 1 || out["min_available"] != 2 || out["max_price_cny"] != 300.0 {
		t.Fatalf("result metadata: %#v", out)
	}
}

func TestRecommendationConstraintsPersistAndInvalidateAcrossTurns(t *testing.T) {
	query := MustNewTool("query_product_catalog", "read", func(_ context.Context, in struct {
		Recommend    bool     `json:"recommend"`
		Keyword      string   `json:"keyword"`
		MaxPriceCNY  *float64 `json:"max_price_cny"`
		MinAvailable int      `json:"min_available"`
	}) (map[string]any, error) {
		all := []map[string]any{
			{"sku": "SKU-M1", "item_name": "4K Monitor Pro", "price_cny": 480.0, "available": 3.0},
			{"sku": "SKU-M2", "item_name": "Office Monitor", "price_cny": 260.0, "available": 3.0},
			{"sku": "SKU-K1", "item_name": "Mechanical Keyboard", "price_cny": 200.0, "available": 3.0},
		}
		kw := strings.ToLower(strings.TrimSpace(in.Keyword))
		var filtered []map[string]any
		for _, it := range all {
			price := it["price_cny"].(float64)
			if in.MaxPriceCNY != nil && price > *in.MaxPriceCNY {
				continue
			}
			if kw != "" && !strings.Contains(strings.ToLower(fmt.Sprint(it["item_name"])), kw) {
				continue
			}
			filtered = append(filtered, it)
		}
		out := map[string]any{"items": filtered, "total": len(filtered)}
		if in.Recommend {
			out["min_available"] = max(in.MinAvailable, 1)
			if in.MaxPriceCNY != nil {
				out["max_price_cny"] = *in.MaxPriceCNY
			}
		}
		return out, nil
	})

	const draft = `{"picks":[{"sku":"SKU-M1","reason":"分辨率高","tradeoff":"价格偏高"},{"sku":"SKU-M2","reason":"符合预算","tradeoff":"支架较基础"},{"sku":"SKU-K1","reason":"价格便宜","tradeoff":"不是显示器"}]}`
	llm := &fakeADKModel{name: "multi-turn", steps: []fakeADKStep{
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			call := &genai.FunctionCall{ID: "c1", Name: "query_product_catalog", Args: map[string]any{
				"recommend": true, "keyword": "monitor", "max_price_cny": 500.0, "min_available": 2.0,
			}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft, genai.RoleModel), TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			// The model revises only the budget and forgets the earlier keyword/quantity.
			call := &genai.FunctionCall{ID: "c2", Name: "query_product_catalog", Args: map[string]any{
				"recommend": true, "max_price_cny": 300.0,
			}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft, genai.RoleModel), TurnComplete: true}}, nil
		},
	}}
	eng := NewEngine(mustTestRouter(t, llm, nil, nil), nil)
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

	first := runTurn("想买显示器，预算 500，要 2 台")
	if !strings.Contains(first, "SKU-M1") || !strings.Contains(first, "SKU-M2") || strings.Contains(first, "SKU-K1") {
		t.Fatalf("turn 1 recommendations: %q", first)
	}

	second := runTurn("预算降到 300")
	if !strings.Contains(second, "SKU-M2") || strings.Contains(second, "SKU-M1") || strings.Contains(second, "SKU-K1") {
		t.Fatalf("turn 2 should keep keyword/quantity and drop over-budget picks: %q", second)
	}

	// The second turn's first model call sees the persisted constraints from turn 1;
	// after the tool callback merges the budget revision, the ranking call sees both.
	if len(llm.requests) < 4 {
		t.Fatalf("expected 4 model requests, got %d", len(llm.requests))
	}
	systemPrompt := func(idx int) string {
		var sys strings.Builder
		for _, part := range llm.requests[idx].Config.SystemInstruction.Parts {
			sys.WriteString(part.Text)
		}
		return sys.String()
	}
	turn2First := systemPrompt(2)
	for _, want := range []string{"[Active Shopping Constraints]", "keyword: monitor", "min_available: 2", "max_price_cny: 500.00", "confirmed from: 想买显示器，预算 500，要 2 台"} {
		if !strings.Contains(turn2First, want) {
			t.Errorf("turn 2 first request missing %q", want)
		}
	}
	turn2Ranking := systemPrompt(3)
	for _, want := range []string{"keyword: monitor", "min_available: 2", "max_price_cny: 300.00", "confirmed from: 预算降到 300", "confirmed from: 想买显示器，预算 500，要 2 台"} {
		if !strings.Contains(turn2Ranking, want) {
			t.Errorf("turn 2 ranking request missing %q", want)
		}
	}
}

func TestRecommendationConstraintsBudgetModesAndConversions(t *testing.T) {
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"recommend":     true,
		"budget_mode":   "range",
		"min_total_cny": 900.0,
		"max_total_cny": 1500.0,
		"min_available": 2.0,
	}, "900 到 1500 买两台")
	if c.effectiveBudgetMode() != budgetModeRange || c.BudgetMode != budgetModeRange {
		t.Fatalf("range mode: %+v", c)
	}
	minPrice, maxPrice := c.effectivePriceRange()
	if minPrice == nil || maxPrice == nil || *minPrice != 450 || *maxPrice != 750 {
		t.Fatalf("range unit bounds: %v %v", minPrice, maxPrice)
	}
	for key, want := range map[string]string{
		"budget_mode":   "900 到 1500 买两台",
		"min_total_cny": "900 到 1500 买两台",
		"max_total_cny": "900 到 1500 买两台",
		"min_available": "900 到 1500 买两台",
	} {
		if c.Sources[key] != want {
			t.Fatalf("source %s: %+v", key, c.Sources)
		}
	}

	// Partial follow-up only changes quantity; budget values and sources stay.
	c.applyArgs(map[string]any{"recommend": true, "min_available": 3.0}, "改要三台")
	minPrice, maxPrice = c.effectivePriceRange()
	if minPrice == nil || maxPrice == nil || *minPrice != 300 || *maxPrice != 500 {
		t.Fatalf("range unit bounds after qty change: %v %v", minPrice, maxPrice)
	}
	if c.Sources["min_total_cny"] != "900 到 1500 买两台" || c.Sources["min_available"] != "改要三台" {
		t.Fatalf("sources after partial update: %+v", c.Sources)
	}

	// Switching to around replaces range bounds and derived sources.
	c.applyArgs(map[string]any{
		"recommend":        true,
		"budget_mode":      "around",
		"target_total_cny": 1000.0,
		"min_available":    2.0,
	}, "预算 1000 左右买两台")
	if c.effectiveBudgetMode() != budgetModeAround || c.TargetTotalCNY == nil || *c.TargetTotalCNY != 1000 {
		t.Fatalf("around mode: %+v", c)
	}
	if c.MinTotalCNY != nil || c.MaxTotalCNY != nil {
		t.Fatalf("around should clear range totals: %+v", c)
	}
	if _, ok := c.Sources["min_total_cny"]; ok {
		t.Fatalf("cleared range source survived: %+v", c.Sources)
	}
	if _, ok := c.Sources["max_total_cny"]; ok {
		t.Fatalf("cleared range source survived: %+v", c.Sources)
	}
	minPrice, maxPrice = c.effectivePriceRange()
	if minPrice == nil || maxPrice == nil || *minPrice != 400 || *maxPrice != 525 {
		t.Fatalf("around unit bounds: %v %v", minPrice, maxPrice)
	}
	block := c.instructionBlock()
	for _, want := range []string{
		"budget_mode: around",
		"target_total_cny: 1000.00 (confirmed from: 预算 1000 左右买两台)",
		"effective_price_cny: 400.00-525.00",
		"min_available: 2 (confirmed from: 预算 1000 左右买两台)",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("instruction block missing %q:\n%s", want, block)
		}
	}

	// A fresh max total alone overrides the previous around budget.
	c.applyArgs(map[string]any{"recommend": true, "max_total_cny": 398.0}, "总预算 398")
	if c.effectiveBudgetMode() != budgetModeMax || c.TargetTotalCNY != nil {
		t.Fatalf("max override: %+v", c)
	}
	if _, ok := c.Sources["target_total_cny"]; ok {
		t.Fatalf("target source survived max override: %+v", c.Sources)
	}
	minPrice, maxPrice = c.effectivePriceRange()
	if minPrice != nil || maxPrice == nil || *maxPrice != 199 {
		t.Fatalf("max total ceiling: v=%v %v", minPrice, maxPrice)
	}

	// Explicit clear removes budget values, mode, and their sources while keeping quantity.
	c.applyArgs(map[string]any{
		"budget_mode":      "",
		"max_total_cny":    nil,
		"target_total_cny": nil,
	}, "不限预算")
	if c.hasBudget() || c.BudgetMode != "" {
		t.Fatalf("budget not cleared: %+v", c)
	}
	for _, key := range []string{"budget_mode", "max_total_cny", "min_total_cny", "target_total_cny"} {
		if _, ok := c.Sources[key]; ok {
			t.Fatalf("cleared source %s survived: %+v", key, c.Sources)
		}
	}
	if c.MinAvailable == nil || *c.MinAvailable != 2 {
		t.Fatalf("quantity dropped on budget clear: %+v", c)
	}
	if c.Sources["min_available"] != "预算 1000 左右买两台" {
		t.Fatalf("unchanged quantity source changed: %+v", c.Sources)
	}
}

func TestRecommendationConstraintsStructuredSpecSourcesAndInstruction(t *testing.T) {
	const first = "买台笔记本 4000 到 6000，办公出差用，不要苹果，优先 ThinkPad，要 16GB 内存，轻便点，预算是否含税？"
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"recommend":             true,
		"keyword":               "laptop",
		"min_available":         1.0,
		"budget_mode":           "range",
		"min_total_cny":         4000.0,
		"max_total_cny":         6000.0,
		"use_cases":             []any{"办公", "出差"},
		"brand_preferences":     map[string]any{"preferred": []any{"ThinkPad"}, "excluded": []any{"Apple"}},
		"hard_constraints":      []string{"16GB 内存"},
		"soft_preferences":      []any{"轻便"},
		"pending_confirmations": []string{"预算是否含税"},
	}, first)
	if len(c.UseCases) != 2 || c.UseCases[0] != "办公" || c.UseCases[1] != "出差" {
		t.Fatalf("use_cases: %+v", c.UseCases)
	}
	if len(c.BrandPreferences.Preferred) != 1 || c.BrandPreferences.Preferred[0] != "ThinkPad" {
		t.Fatalf("preferred brands: %+v", c.BrandPreferences)
	}
	if len(c.BrandPreferences.Excluded) != 1 || c.BrandPreferences.Excluded[0] != "Apple" {
		t.Fatalf("excluded brands: %+v", c.BrandPreferences)
	}
	if len(c.HardConstraints) != 1 || c.HardConstraints[0] != "16GB 内存" || len(c.SoftPreferences) != 1 || len(c.PendingConfirmations) != 1 {
		t.Fatalf("structured lists: %+v", c)
	}
	for _, key := range []string{
		"keyword", "budget_mode", "min_total_cny", "max_total_cny", "use_cases",
		"brand_preferences.preferred", "brand_preferences.excluded",
		"hard_constraints", "soft_preferences", "pending_confirmations",
	} {
		if c.Sources[key] != first {
			t.Fatalf("source %s: %+v", key, c.Sources)
		}
	}
	block := c.instructionBlock()
	for _, want := range []string{
		"- keyword: laptop (confirmed from: " + first + ")",
		"- budget_mode: range (confirmed from: " + first + ")",
		"- min_total_cny: 4000.00 (confirmed from: " + first + ")",
		"- max_total_cny: 6000.00 (confirmed from: " + first + ")",
		"- effective_price_cny: 4000.00-6000.00",
		"- use_cases: 办公, 出差 (confirmed from: " + first + ")",
		"- brand_preferences.preferred: ThinkPad (confirmed from: " + first + ")",
		"- brand_preferences.excluded: Apple (confirmed from: " + first + ")",
		"- hard_constraints: 16GB 内存 (confirmed from: " + first + ")",
		"- soft_preferences: 轻便 (confirmed from: " + first + ")",
		"- pending_confirmations: 预算是否含税 (confirmed from: " + first + ")",
		"never silently drop an active constraint",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("instruction block missing %q:\n%s", want, block)
		}
	}

	// Same list value in a later reply keeps the original source.
	c.applyArgs(map[string]any{
		"recommend":       true,
		"use_cases":       []any{"办公", "出差"},
		"brand_preferred": []any{"ThinkPad"},
	}, "还是办公出差用")
	if c.Sources["use_cases"] != first || c.Sources["brand_preferences.preferred"] != first {
		t.Fatalf("same list value changed source: %+v", c.Sources)
	}

	// Changing a list field replaces it and records the new utterance; clearing removes source.
	c.applyArgs(map[string]any{"soft_preferences": []any{"超长续航", "轻便"}}, "更看重续航")
	if len(c.SoftPreferences) != 2 || c.Sources["soft_preferences"] != "更看重续航" {
		t.Fatalf("soft preferences update: %+v %+v", c.SoftPreferences, c.Sources)
	}
	c.applyArgs(map[string]any{"pending_confirmations": []any{}}, "预算含税清楚了")
	if len(c.PendingConfirmations) != 0 {
		t.Fatalf("pending confirmations not cleared: %+v", c.PendingConfirmations)
	}
	if _, ok := c.Sources["pending_confirmations"]; ok {
		t.Fatalf("cleared pending source survived: %+v", c.Sources)
	}

	spec := c.purchaseSpecSummary(true)
	if spec["budget_mode"] != "range" {
		t.Fatalf("summary budget mode: %+v", spec)
	}
	sources, ok := spec["sources"].(map[string]string)
	if !ok || sources["hard_constraints"] != first {
		t.Fatalf("summary sources: %+v", spec["sources"])
	}
	if _, ok := spec["pending_confirmations"]; ok {
		t.Fatalf("cleared pending confirmation leaked into summary: %+v", spec)
	}
}

func TestRecommendationConstraintsFilterResultEnforcesStructuredSpec(t *testing.T) {
	items := []map[string]any{
		{"sku": "SKU-A", "item_name": "Alpha Monitor", "description": "办公显示器", "specs": []any{"USB-C"}, "price_cny": 480.0, "available": 3.0},
		{"sku": "SKU-B", "item_name": "Beta Monitor", "description": "Gamma 面板", "specs": []any{"USB-C"}, "price_cny": 450.0, "available": 3.0},
		{"sku": "SKU-C", "item_name": "Alpha Monitor Lite", "description": "低价", "price_cny": 380.0, "available": 3.0},
		{"sku": "SKU-D", "item_name": "Alpha Monitor Pro", "specs": []any{"Gamma 品牌"}, "price_cny": 500.0, "available": 3.0},
		{"sku": "SKU-E", "item_name": "Alpha Monitor Stock", "price_cny": 460.0, "available": 1.0},
		{"sku": "SKU-F", "item_name": "Alpha Keyboard", "price_cny": 460.0, "available": 3.0},
	}
	result := map[string]any{"items": items, "total": len(items), "catalog_total": len(items)}
	var c recommendationConstraints
	c.applyArgs(map[string]any{
		"keyword":               "monitor",
		"budget_mode":           "around",
		"target_total_cny":      1000.0,
		"min_available":         2.0,
		"brand_excluded":        []any{"Gamma"},
		"brand_preferred":       []any{"Alpha"},
		"hard_constraints":      []any{"不存在的自由文本硬约束"},
		"use_cases":             []any{"办公"},
		"pending_confirmations": []any{"是否需要发票"},
	}, "预算 1000 左右两台显示器，不要 Gamma，优先 Alpha")

	out := c.filterResult(result)
	filtered, ok := out["items"].([]map[string]any)
	if !ok || len(filtered) != 1 || filtered[0]["sku"] != "SKU-A" {
		t.Fatalf("filtered items: %#v", out["items"])
	}
	if out["min_price_cny"] != 400.0 || out["max_price_cny"] != 525.0 || out["min_available"] != 2 {
		t.Fatalf("result bounds metadata: %#v", out)
	}
	if _, hasNoMatch := out["no_match"]; hasNoMatch {
		t.Fatalf("unexpected no_match: %#v", out)
	}
	spec, ok := out["purchase_spec"].(map[string]any)
	if !ok {
		t.Fatalf("missing purchase spec: %#v", out)
	}
	if spec["budget_mode"] != "around" || spec["target_total_cny"] != 1000.0 {
		t.Fatalf("spec budget: %#v", spec)
	}
	brands, ok := spec["brand_preferences"].(map[string]any)
	if !ok {
		t.Fatalf("spec brands: %#v", spec)
	}
	if pref, _ := brands["preferred"].([]string); len(pref) != 1 || pref[0] != "Alpha" {
		t.Fatalf("preferred brands in spec: %#v", brands)
	}
	if excluded, _ := brands["excluded"].([]string); len(excluded) != 1 || excluded[0] != "Gamma" {
		t.Fatalf("excluded brands in spec: %#v", brands)
	}
	if pending, _ := spec["pending_confirmations"].([]string); len(pending) != 1 || pending[0] != "是否需要发票" {
		t.Fatalf("pending confirmations in spec: %#v", spec)
	}
	if sources, _ := spec["sources"].(map[string]string); sources["keyword"] != "预算 1000 左右两台显示器，不要 Gamma，优先 Alpha" {
		t.Fatalf("sources in spec: %#v", spec["sources"])
	}

	c.applyArgs(map[string]any{"keyword": "no-such-category"}, "换个品类看看")
	empty := c.filterResult(result)
	if empty["total"] != 0 || empty["no_match"] != true {
		t.Fatalf("expected no match: %#v", empty)
	}
	if empty["catalog_total"] != len(items) {
		t.Fatalf("catalog total before filters: %#v", empty["catalog_total"])
	}
	hint, _ := empty["no_match_hint"].(string)
	for _, want := range []string{"No product matches", "relax", "keyword", "budget", "Pending confirmations: 是否需要发票"} {
		if !strings.Contains(hint, want) {
			t.Errorf("no match hint missing %q: %s", want, hint)
		}
	}
	relaxable, _ := empty["relaxable_constraints"].([]string)
	if len(relaxable) == 0 {
		t.Fatalf("missing relaxable constraints: %#v", empty)
	}
}

func TestShortlistRenderLanguageStaleSKUAndBounds(t *testing.T) {
	minPrice, maxPrice := 90.0, 150.0
	s := shortlist{
		Items: []catalogCandidate{
			{SKU: "SKU-A", Name: "Alpha", Price: 100, Available: 3},
			{SKU: "SKU-B", Name: "Beta", Price: 200, Available: 3},
		},
		MinAvailable: 1,
		MinPrice:     &minPrice,
		MaxPrice:     &maxPrice,
	}
	if text, status := s.render(`{"picks":[{"sku":"SKU-A","reason":"支持USB-C接口，适合办公","tradeoff":"只有基础支架"}]}`, false); status != "recommended" || !strings.Contains(text, "SKU-A") {
		t.Fatalf("valid Chinese draft: %q %q", text, status)
	}
	withSpecs := shortlist{Items: []catalogCandidate{{SKU: "SKU-K", Name: "Keyboard", Price: 100, Available: 3, Specs: []string{"CNC 铝坨坨", "Gasket 结构"}}}, MinAvailable: 1}
	if text, status := withSpecs.render(`{"picks":[{"sku":"SKU-K","reason":"Gasket 结构配 EQ 调音，打字舒适","tradeoff":"CNC 机身略沉"}]}`, false); status != "recommended" || !strings.Contains(text, "SKU-K") {
		t.Fatalf("verified product terms should be allowed: %q %q", text, status)
	}
	for _, tc := range []struct {
		draft string
		en    bool
	}{
		{`{"picks":[{"sku":"SKU-A","reason":"Fits budget","tradeoff":"Basic stand"}]}`, false},
		{`{"picks":[{"sku":"SKU-A","reason":"High 性价比","tradeoff":"基础支架"}]}`, false},
		{`{"picks":[{"sku":"SKU-B","reason":"价格合适","tradeoff":"略重"}]}`, false},
		{`{"picks":[{"sku":"SKU-EXPIRED","reason":"价格合适","tradeoff":"略重"}]}`, false},
		{`{"picks":[{"sku":"SKU-A","reason":"性价比高","tradeoff":"支架一般"}]}`, true},
		{`{"picks":[{"sku":"SKU-A","reason":"Good value"}]}`, true},
	} {
		if _, status := s.render(tc.draft, tc.en); status != "invalid" {
			t.Errorf("expected invalid for %s (en=%v), got %s", tc.draft, tc.en, status)
		}
	}
	if text, status := s.render(`这是推荐：{"picks":[{"sku":"SKU-A","reason":"办公够用","tradeoff":"接口较少"}]}`, false); status != "recommended" || !strings.Contains(text, "SKU-A") {
		t.Fatalf("wrapped JSON draft: %q %q", text, status)
	}
	if _, status := s.render(`{"picks":[{"sku":"SKU-A","reason":"Good value","tradeoff":"Basic stand"}]}`, true); status != "recommended" {
		t.Fatalf("valid English draft: %s", status)
	}
	if _, status := s.render(`{"picks":[]}`, false); status != "no_match" {
		t.Fatalf("empty picks: %s", status)
	}
	// A stale candidate outside an updated lower/upper bound must not be rendered.
	updatedMin := 150.0
	stale := shortlist{
		Items:        []catalogCandidate{{SKU: "SKU-OLD", Name: "Old", Price: 100, Available: 3}, {SKU: "SKU-NEW", Name: "New", Price: 180, Available: 3}},
		MinAvailable: 2,
		MinPrice:     &updatedMin,
	}
	text, status := stale.render(`{"picks":[{"sku":"SKU-OLD","reason":"价格便宜","tradeoff":"库存一般"},{"sku":"SKU-NEW","reason":"符合新预算","tradeoff":"略贵"}]}`, false)
	if status != "recommended" || strings.Contains(text, "SKU-OLD") || !strings.Contains(text, "SKU-NEW") {
		t.Fatalf("stale candidate leaked: %q %q", text, status)
	}
}

func TestPurchaseSpecPersistsAndRefiltersAcrossADKTurns(t *testing.T) {
	query := MustNewTool("query_product_catalog", "read", func(_ context.Context, in struct {
		Recommend    bool     `json:"recommend"`
		Keyword      string   `json:"keyword"`
		MinAvailable int      `json:"min_available"`
		MaxPriceCNY  *float64 `json:"max_price_cny"`
	}) (map[string]any, error) {
		all := []map[string]any{
			{"sku": "SKU-M1", "item_name": "4K Monitor Pro", "description": "专业办公", "price_cny": 480.0, "available": 3.0},
			{"sku": "SKU-M2", "item_name": "Office Monitor", "description": "护眼办公", "price_cny": 520.0, "available": 3.0},
			{"sku": "SKU-M3", "item_name": "Budget Monitor", "description": "入门办公", "price_cny": 380.0, "available": 3.0},
			{"sku": "SKU-M4", "item_name": "Gamma Monitor", "description": "Gamma 面板", "price_cny": 450.0, "available": 3.0},
			{"sku": "SKU-K1", "item_name": "Mechanical Keyboard", "price_cny": 450.0, "available": 3.0},
			{"sku": "SKU-LOW", "item_name": "Monitor Low Stock", "price_cny": 450.0, "available": 1.0},
		}
		// Deliberately return the full catalog regardless of args so the afterTool
		// state merge must re-filter even when the model omits earlier constraints.
		_ = in
		return map[string]any{"items": all, "total": len(all)}, nil
	})

	const draft1 = `{"picks":[{"sku":"SKU-M1","reason":"分辨率高，适合办公","tradeoff":"价格偏高"},{"sku":"SKU-M2","reason":"适合长时间办公","tradeoff":"机身略重"}]}`
	const draft2 = `{"picks":[{"sku":"SKU-M3","reason":"价格便宜","tradeoff":"性能一般"},{"sku":"SKU-M2","reason":"符合预算与库存","tradeoff":"机身略重"}]}`
	llm := &fakeADKModel{name: "purchase-spec", steps: []fakeADKStep{
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			call := &genai.FunctionCall{ID: "c1", Name: "query_product_catalog", Args: map[string]any{
				"recommend": true, "keyword": "monitor", "budget_mode": "around",
				"target_total_cny": 1000.0, "min_available": 2.0,
				"use_cases": []any{"办公"}, "brand_excluded": []any{"Gamma"},
				"hard_constraints": []any{"低蓝光"}, "soft_preferences": []any{"轻便"},
				"pending_confirmations": []any{"预算是否按两台合计"},
			}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft1, genai.RoleModel), TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			// Turn 2 omits every earlier constraint except recommend=true.
			call := &genai.FunctionCall{ID: "c2", Name: "query_product_catalog", Args: map[string]any{"recommend": true}}
			return []*model.LLMResponse{{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: call}}}, TurnComplete: true}}, nil
		},
		func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
			return []*model.LLMResponse{{Content: genai.NewContentFromText(draft2, genai.RoleModel), TurnComplete: true}}, nil
		},
	}}
	eng := NewEngine(mustTestRouter(t, llm, nil, nil), nil)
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

	const firstMsg = "预算 1000 左右买两台显示器，办公用，不要 Gamma，要低蓝光，轻便点，预算是否按两台合计？"
	first := runTurn(firstMsg)
	if !strings.Contains(first, "SKU-M1") || !strings.Contains(first, "SKU-M2") ||
		strings.Contains(first, "SKU-M3") || strings.Contains(first, "SKU-M4") ||
		strings.Contains(first, "SKU-K1") || strings.Contains(first, "SKU-LOW") {
		t.Fatalf("turn 1 recommendations: %q", first)
	}
	second := runTurn("再看看")
	if !strings.Contains(second, "SKU-M2") || strings.Contains(second, "SKU-M3") || strings.Contains(second, "SKU-M1") {
		t.Fatalf("turn 2 should refilter with persisted spec and drop stale pick: %q", second)
	}
	if len(llm.requests) < 4 {
		t.Fatalf("expected 4 model requests, got %d", len(llm.requests))
	}
	systemPrompt := func(idx int) string {
		var sys strings.Builder
		for _, part := range llm.requests[idx].Config.SystemInstruction.Parts {
			sys.WriteString(part.Text)
		}
		return sys.String()
	}
	for _, idx := range []int{2, 3} {
		sys := systemPrompt(idx)
		for _, want := range []string{
			"[Active Shopping Constraints]",
			"keyword: monitor",
			"budget_mode: around",
			"target_total_cny: 1000.00",
			"effective_price_cny: 400.00-525.00",
			"min_available: 2",
			"use_cases: 办公",
			"brand_preferences.excluded: Gamma",
			"hard_constraints: 低蓝光",
			"soft_preferences: 轻便",
			"pending_confirmations: 预算是否按两台合计",
			"confirmed from: " + firstMsg,
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("model request %d missing %q", idx, want)
			}
		}
	}

	var resp map[string]any
	for _, content := range llm.requests[3].Contents {
		if content == nil {
			continue
		}
		for _, part := range content.Parts {
			if part != nil && part.FunctionResponse != nil && part.FunctionResponse.Name == "query_product_catalog" {
				resp = part.FunctionResponse.Response
			}
		}
	}
	if resp == nil {
		t.Fatal("missing query_product_catalog function response in turn 2 ranking request")
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if wrapped, ok := resp["untrusted_tool_output"].(string); ok {
		start, end := strings.Index(wrapped, "{"), strings.LastIndex(wrapped, "}")
		if start >= 0 && end > start {
			raw = []byte(wrapped[start : end+1])
		}
	}
	var decoded struct {
		Total int `json:"total"`
		Items []struct {
			SKU string `json:"sku"`
		} `json:"items"`
		PurchaseSpec struct {
			BudgetMode           string   `json:"budget_mode"`
			TargetTotalCNY       *float64 `json:"target_total_cny"`
			MinAvailable         int      `json:"min_available"`
			UseCases             []string `json:"use_cases"`
			HardConstraints      []string `json:"hard_constraints"`
			SoftPreferences      []string `json:"soft_preferences"`
			PendingConfirmations []string `json:"pending_confirmations"`
			BrandPreferences     struct {
				Excluded []string `json:"excluded"`
			} `json:"brand_preferences"`
			Sources map[string]string `json:"sources"`
		} `json:"purchase_spec"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode tool result: %v\n%s", err, raw)
	}
	if decoded.Total != 2 || len(decoded.Items) != 2 {
		t.Fatalf("turn 2 tool result not refiltered: %s", raw)
	}
	skus := map[string]bool{}
	for _, item := range decoded.Items {
		skus[item.SKU] = true
	}
	if !skus["SKU-M1"] || !skus["SKU-M2"] || skus["SKU-M3"] || skus["SKU-M4"] {
		t.Fatalf("turn 2 refiltered items: %v", skus)
	}
	spec := decoded.PurchaseSpec
	if spec.BudgetMode != "around" || spec.TargetTotalCNY == nil || *spec.TargetTotalCNY != 1000 || spec.MinAvailable != 2 {
		t.Fatalf("turn 2 purchase spec budget: %+v", spec)
	}
	if len(spec.UseCases) != 1 || spec.UseCases[0] != "办公" || len(spec.HardConstraints) != 1 || len(spec.SoftPreferences) != 1 || len(spec.PendingConfirmations) != 1 {
		t.Fatalf("turn 2 purchase spec lists: %+v", spec)
	}
	if len(spec.BrandPreferences.Excluded) != 1 || spec.BrandPreferences.Excluded[0] != "Gamma" {
		t.Fatalf("turn 2 purchase spec brands: %+v", spec)
	}
	if spec.Sources["keyword"] != firstMsg || spec.Sources["use_cases"] != firstMsg {
		t.Fatalf("turn 2 purchase spec sources: %+v", spec.Sources)
	}
}

func TestFilterResultDropsStaleProductDetails(t *testing.T) {
	c := recommendationConstraints{Keyword: new("monitor")}
	result := map[string]any{
		"items": []any{
			map[string]any{"sku": "SKU-M2", "item_name": "Office Monitor", "price_cny": 260.0, "available": 3.0},
			map[string]any{"sku": "SKU-K1", "item_name": "Keyboard", "price_cny": 100.0, "available": 3.0},
		},
		"product_details": []any{
			map[string]any{"sku": "SKU-M2", "title": "Office Monitor", "content": "details"},
			map[string]any{"sku": "SKU-K1", "title": "Keyboard", "content": "stale"},
		},
	}
	filtered := c.filterResult(result)
	details, ok := filtered["product_details"].([]map[string]any)
	if !ok || len(details) != 1 || details[0]["sku"] != "SKU-M2" {
		t.Fatalf("expected stale detail filtered out, got %#v", filtered["product_details"])
	}
}
