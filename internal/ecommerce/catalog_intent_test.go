package ecommerce

import (
	"testing"

	"github.com/9Ashwin/vera/internal/assistant"
)

func TestInferCatalogKeywordFromVisitorQuery(t *testing.T) {
	items := CanonicalCatalog()
	for _, tc := range []struct {
		query string
		want  string
	}{
		{"我想买耳机，总预算 300 到 500 元，要 2 台", "耳机"},
		{"改推荐机械键盘吧，预算 400 元以内", "机械键盘"},
		{"想买个便携咖啡机", "便携咖啡机"},
		{"预算 300 到 500 元，要 2 台，有现货的推荐一下", ""},
	} {
		if got := inferCatalogKeyword(items, tc.query); got != tc.want {
			t.Errorf("inferCatalogKeyword(%q) = %q, want %q", tc.query, got, tc.want)
		}
	}
}

func TestParseRequestedCatalogQuantity(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"我想买耳机，总预算 300 到 500 元，要 2 台", 2},
		{"两台通勤耳机", 2},
		{"现货 1 件也可以", 1},
		{"预算 500 元以内", 0},
		{"我要十件", 10},
	} {
		if got := parseRequestedCatalogQuantity(tc.text); got != tc.want {
			t.Errorf("parseRequestedCatalogQuantity(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

func TestApplyCatalogIntentOverridesMissedModelFields(t *testing.T) {
	items := CanonicalCatalog()
	in := queryCatalogInput{Recommend: true, MinAvailable: 1}
	changed := map[string]any{}
	query := "我想买耳机，总预算 300 到 500 元，要 2 台，通勤和办公用"
	applyCatalogQuantityIntent(&in, query, changed)
	applyCatalogKeywordIntent(&in, items, query, changed)
	if in.MinAvailable != 2 || in.Keyword != "耳机" {
		t.Fatalf("intent not applied: min=%d keyword=%q", in.MinAvailable, in.Keyword)
	}
	if changed["min_available"] != 2 || changed["keyword"] != "耳机" {
		t.Fatalf("changed args = %#v", changed)
	}
	// Explicit model keyword must not be overwritten.
	explicit := queryCatalogInput{Recommend: true, Keyword: "键盘", MinAvailable: 1}
	explicitChanged := map[string]any{}
	applyCatalogKeywordIntent(&explicit, items, "推荐耳机", explicitChanged)
	if explicit.Keyword != "键盘" || len(explicitChanged) != 0 {
		t.Fatalf("explicit keyword overwritten: %q %#v", explicit.Keyword, explicitChanged)
	}
}

func TestPrepareCatalogIntentPrefersCurrentUserQuery(t *testing.T) {
	ctx := assistant.WithTurnContext(t.Context(), assistant.TurnContext{
		CurrentUserQuery: "我想买耳机，要 2 台，总预算 300 到 500 元",
		RecentUserQuery:  "你好",
	})
	in := queryCatalogInput{Recommend: true, MinAvailable: 1}
	query, args := prepareCatalogIntent(ctx, &in, CanonicalCatalog())
	if query == "" || in.MinAvailable != 2 || in.Keyword != "耳机" {
		t.Fatalf("intent = query %q, in %+v, args %#v", query, in, args)
	}
	if args["min_available"] != 2 || args["keyword"] != "耳机" {
		t.Fatalf("changed args = %#v", args)
	}
}
