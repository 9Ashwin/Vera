package ecommerce

import (
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/assistant"
)

func newPurchaseSpecCatalog() *Service {
	svc := NewService()
	svc.catalog = []CatalogItem{
		{SKU: "SKU-A100", ItemName: "Alpha Book", PriceCNY: 100, Available: 5, Specs: []string{"USB-C", "Student"}},
		{SKU: "SKU-B150", ItemName: "Beta Book", PriceCNY: 150, Available: 5, Description: "made by Gamma"},
		{SKU: "SKU-C200", ItemName: "Gamma Book", PriceCNY: 200, Available: 4, Specs: []string{"Gamma 面板"}},
		{SKU: "SKU-D250", ItemName: "Alpha Pro Book", PriceCNY: 250, Available: 5, Specs: []string{"Gaming"}},
		{SKU: "SKU-E300", ItemName: "Delta Book", PriceCNY: 300, Available: 2},
		{SKU: "SKU-F050", ItemName: "Cheap Book", PriceCNY: 50, Available: 5},
		{SKU: "SKU-LOW", ItemName: "Alpha LowStock", PriceCNY: 100, Available: 1},
	}
	return svc
}

func purchaseSpecCatalogTool(t *testing.T) assistant.Tool {
	t.Helper()
	eng := assistant.NewEngine(nil, nil)
	RegisterTools(eng, newPurchaseSpecCatalog(), nil)
	for _, tool := range eng.BaseTools() {
		if tool.Name() == "query_product_catalog" {
			return tool
		}
	}
	t.Fatal("missing query_product_catalog tool")
	return assistant.Tool{}
}

func executeCatalogTool(t *testing.T, lookup assistant.Tool, args string) map[string]any {
	t.Helper()
	out, err := lookup.Execute(t.Context(), []byte(args))
	if err != nil {
		t.Fatalf("%s: %v", args, err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("%s: result type %T", args, out)
	}
	return result
}

func catalogSKUs(result map[string]any) map[string]bool {
	skus := map[string]bool{}
	items, _ := result["items"].([]CatalogItem)
	for _, it := range items {
		skus[it.SKU] = true
	}
	return skus
}

func TestCatalogToolBudgetModesValidationAndSummary(t *testing.T) {
	lookup := purchaseSpecCatalogTool(t)

	// max mode: total ceiling converts to a per-unit ceiling and max_price_cny can tighten it.
	maxResult := executeCatalogTool(t, lookup, `{"recommend":true,"max_total_cny":300,"min_available":2}`)
	if maxResult["total"] != 3 || maxResult["max_price_cny"] != 150.0 || maxResult["min_price_cny"] != nil {
		t.Fatalf("max mode conversion: %#v", maxResult)
	}
	if skus := catalogSKUs(maxResult); !skus["SKU-A100"] || !skus["SKU-B150"] || !skus["SKU-F050"] || skus["SKU-D250"] {
		t.Fatalf("max mode skus: %v", skus)
	}
	tightened := executeCatalogTool(t, lookup, `{"recommend":true,"max_total_cny":300,"max_price_cny":120,"min_available":2}`)
	if tightened["total"] != 2 || tightened["max_price_cny"] != 120.0 {
		t.Fatalf("max mode tightened: %#v", tightened)
	}
	if skus := catalogSKUs(tightened); !skus["SKU-A100"] || !skus["SKU-F050"] || skus["SKU-B150"] {
		t.Fatalf("tightened skus: %v", skus)
	}

	// range mode: lower/upper total bounds convert to inclusive per-unit bounds.
	rangeResult := executeCatalogTool(t, lookup, `{"recommend":true,"budget_mode":"range","min_total_cny":200,"max_total_cny":500,"min_available":2}`)
	if rangeResult["total"] != 4 || rangeResult["min_price_cny"] != 100.0 || rangeResult["max_price_cny"] != 250.0 {
		t.Fatalf("range mode: %#v", rangeResult)
	}
	spec, ok := rangeResult["purchase_spec"].(map[string]any)
	if !ok || spec["budget_mode"] != "range" || spec["min_price_cny"] != 100.0 || spec["max_price_cny"] != 250.0 ||
		spec["min_total_cny"] != 200.0 || spec["max_total_cny"] != 500.0 || spec["min_available"] != 2 {
		t.Fatalf("range purchase spec: %#v", rangeResult["purchase_spec"])
	}
	if skus := catalogSKUs(rangeResult); !skus["SKU-A100"] || !skus["SKU-B150"] || !skus["SKU-C200"] || !skus["SKU-D250"] ||
		skus["SKU-F050"] || skus["SKU-E300"] || skus["SKU-LOW"] {
		t.Fatalf("range mode skus: %v", skus)
	}

	// around mode: target total normalizes to 80%-105% and converts by quantity.
	aroundResult := executeCatalogTool(t, lookup, `{"recommend":true,"budget_mode":"around","target_total_cny":500,"min_available":2,"use_cases":["办公"],"hard_constraints":["低蓝光"],"soft_preferences":["轻便"],"pending_confirmations":["预算是否含税"],"brand_preferred":["Alpha"],"brand_excluded":["Gamma"]}`)
	if aroundResult["total"] != 1 || aroundResult["min_price_cny"] != 200.0 || aroundResult["max_price_cny"] != 262.5 {
		t.Fatalf("around mode bounds: %#v", aroundResult)
	}
	if skus := catalogSKUs(aroundResult); !skus["SKU-D250"] || skus["SKU-C200"] || skus["SKU-B150"] {
		t.Fatalf("around mode skus: %v", skus)
	}
	spec, ok = aroundResult["purchase_spec"].(map[string]any)
	if !ok || spec["budget_mode"] != "around" || spec["target_total_cny"] != 500.0 ||
		spec["effective_min_total_cny"] != 400.0 || spec["effective_max_total_cny"] != 525.0 {
		t.Fatalf("around purchase spec: %#v", aroundResult["purchase_spec"])
	}
	if uses, _ := spec["use_cases"].([]string); len(uses) != 1 || uses[0] != "办公" {
		t.Fatalf("use_cases in spec: %#v", spec)
	}
	if hard, _ := spec["hard_constraints"].([]string); len(hard) != 1 || hard[0] != "低蓝光" {
		t.Fatalf("hard_constraints in spec: %#v", spec)
	}
	if soft, _ := spec["soft_preferences"].([]string); len(soft) != 1 || soft[0] != "轻便" {
		t.Fatalf("soft_preferences in spec: %#v", spec)
	}
	if pending, _ := spec["pending_confirmations"].([]string); len(pending) != 1 || pending[0] != "预算是否含税" {
		t.Fatalf("pending_confirmations in spec: %#v", spec)
	}
	brands, ok := spec["brand_preferences"].(map[string]any)
	if !ok {
		t.Fatalf("brand_preferences in spec: %#v", spec)
	}
	if pref, _ := brands["preferred"].([]string); len(pref) != 1 || pref[0] != "Alpha" {
		t.Fatalf("preferred brands: %#v", brands)
	}
	if excluded, _ := brands["excluded"].([]string); len(excluded) != 1 || excluded[0] != "Gamma" {
		t.Fatalf("excluded brands: %#v", brands)
	}
	if _, ok := aroundResult["validation"].(map[string]any); !ok {
		t.Fatalf("missing validation summary: %#v", aroundResult)
	}

	// around with a third item exercises rounding down on the upper bound.
	third := executeCatalogTool(t, lookup, `{"recommend":true,"budget_mode":"around","target_total_cny":400,"min_available":3}`)
	if third["min_price_cny"] != 106.67 || third["max_price_cny"] != 140.0 {
		t.Fatalf("around per-unit rounding: %#v", third)
	}

	for _, args := range []string{
		`{"recommend":true,"min_available":-1}`,
		`{"recommend":true,"max_price_cny":-1}`,
		`{"recommend":true,"max_total_cny":-1}`,
		`{"recommend":true,"min_total_cny":-1}`,
		`{"recommend":true,"target_total_cny":-1}`,
		`{"recommend":true,"budget_mode":"bogus"}`,
		`{"recommend":true,"budget_mode":"range","min_total_cny":200}`,
		`{"recommend":true,"budget_mode":"range","max_total_cny":500}`,
		`{"recommend":true,"budget_mode":"range","min_total_cny":500,"max_total_cny":400}`,
		`{"recommend":true,"budget_mode":"around"}`,
		`{"recommend":true,"budget_mode":"around","target_total_cny":0}`,
		`{"recommend":true,"budget_mode":"around","target_total_cny":500,"min_total_cny":200,"max_total_cny":600}`,
		`{"recommend":true,"budget_mode":"max","min_total_cny":100}`,
		`{"recommend":true,"budget_mode":"max","target_total_cny":500}`,
	} {
		if _, err := lookup.Execute(t.Context(), []byte(args)); err == nil {
			t.Errorf("accepted invalid args %s", args)
		}
	}
}

func TestCatalogToolBrandExclusionPreferenceAndNoMatchHint(t *testing.T) {
	lookup := purchaseSpecCatalogTool(t)

	// Excluded brands filter deterministically by name/description/specs.
	excluded := executeCatalogTool(t, lookup, `{"recommend":true,"keyword":"book","brand_excluded":["Gamma"]}`)
	skus := catalogSKUs(excluded)
	if skus["SKU-B150"] || skus["SKU-C200"] {
		t.Fatalf("excluded brand items leaked: %v", skus)
	}
	if !skus["SKU-A100"] || !skus["SKU-D250"] || !skus["SKU-E300"] {
		t.Fatalf("excluded brand over-filtered: %v", skus)
	}

	// Preferred brands are preference info only; non-preferred brands stay eligible.
	preferred := executeCatalogTool(t, lookup, `{"recommend":true,"keyword":"book","brand_preferred":["Alpha"]}`)
	prefSkus := catalogSKUs(preferred)
	if !prefSkus["SKU-A100"] || !prefSkus["SKU-D250"] || !prefSkus["SKU-E300"] || !prefSkus["SKU-F050"] {
		t.Fatalf("preferred brand hard-filtered other brands: %v", prefSkus)
	}

	// Nested brand_preferences object is accepted as an equivalent structure.
	nested := executeCatalogTool(t, lookup, `{"recommend":true,"keyword":"book","brand_preferences":{"preferred":["Alpha"],"excluded":["Gamma"]}}`)
	nestedSkus := catalogSKUs(nested)
	if nestedSkus["SKU-B150"] || nestedSkus["SKU-C200"] || !nestedSkus["SKU-E300"] {
		t.Fatalf("nested brand preferences: %v", nestedSkus)
	}

	noMatch := executeCatalogTool(t, lookup, `{"recommend":true,"keyword":"no-such-item","budget_mode":"range","min_total_cny":200,"max_total_cny":500,"min_available":2,"pending_confirmations":["预算是否包含运费"]}`)
	if noMatch["total"] != 0 || noMatch["no_match"] != true {
		t.Fatalf("expected no match: %#v", noMatch)
	}
	if noMatch["catalog_total"] != 7 {
		t.Fatalf("catalog_total should report pre-filter size: %#v", noMatch["catalog_total"])
	}
	hint, _ := noMatch["no_match_hint"].(string)
	for _, want := range []string{"7 catalog products", "budget", "min_available", "keyword", "Pending confirmations: 预算是否包含运费"} {
		if !strings.Contains(hint, want) {
			t.Errorf("no match hint missing %q: %s", want, hint)
		}
	}
	if strings.Contains(hint, "filterResult") || strings.Contains(hint, "recommendation_constraints") {
		t.Errorf("no match hint leaked internal terminology: %s", hint)
	}
	relaxable, _ := noMatch["relaxable_constraints"].([]string)
	if len(relaxable) < 3 {
		t.Fatalf("relaxable constraints: %#v", noMatch)
	}
	spec, ok := noMatch["purchase_spec"].(map[string]any)
	if !ok {
		t.Fatalf("missing purchase spec on no match: %#v", noMatch)
	}
	if pending, _ := spec["pending_confirmations"].([]string); len(pending) != 1 || pending[0] != "预算是否包含运费" {
		t.Fatalf("pending confirmations on no match: %#v", spec)
	}
}

func TestCatalogToolStructuredArgsRemainOptionalForLegacyLookups(t *testing.T) {
	lookup := purchaseSpecCatalogTool(t)
	legacy := executeCatalogTool(t, lookup, `{}`)
	if legacy["total"] != 7 {
		t.Fatalf("legacy lookup changed: %#v", legacy)
	}
	if _, hasSpec := legacy["purchase_spec"]; hasSpec {
		t.Fatalf("non-recommend lookup should keep legacy shape: %#v", legacy)
	}
	// Empty arrays clear optional structured fields without failing validation.
	cleared := executeCatalogTool(t, lookup, `{"recommend":true,"use_cases":[],"brand_preferred":[],"brand_excluded":[],"hard_constraints":[],"soft_preferences":[],"pending_confirmations":[]}`)
	spec, ok := cleared["purchase_spec"].(map[string]any)
	if !ok {
		t.Fatalf("missing purchase spec: %#v", cleared)
	}
	if _, ok := spec["use_cases"]; ok {
		t.Fatalf("empty use_cases should be omitted: %#v", spec)
	}
}
