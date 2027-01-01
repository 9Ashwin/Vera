package ecommerce

import (
	"context"
	"testing"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/google/uuid"
)

type fakeCatalogKnowledge struct {
	gotQuery string
	gotSKUs  []string
}

func (f *fakeCatalogKnowledge) SearchProductDetails(_ context.Context, _ uuid.UUID, query string, skus []string, _ int) ([]ProductDetailSnippet, error) {
	f.gotQuery = query
	f.gotSKUs = append([]string(nil), skus...)
	return []ProductDetailSnippet{{
		SKU:     "SKU-ANC-PRO",
		Title:   "无线降噪耳机 Pro（SKU-ANC-PRO）商品详情",
		Content: "42dB 混合降噪，适合通勤与专注办公。",
		Score:   0.9,
	}}, nil
}

func TestCatalogToolEnrichesProductDetailsForCandidateSKUs(t *testing.T) {
	fake := &fakeCatalogKnowledge{}
	eng := assistant.NewEngine(nil, nil)
	RegisterTools(eng, NewService(), nil, fake)
	var lookup assistant.Tool
	found := false
	for _, tool := range eng.BaseTools() {
		if tool.Name() == "query_product_catalog" {
			lookup = tool
			found = true
		}
	}
	if !found {
		t.Fatal("missing query_product_catalog tool")
	}
	ctx := assistant.WithTurnContext(t.Context(), assistant.TurnContext{
		WorkspaceID:     uuid.New(),
		RecentUserQuery: "通勤用的降噪耳机",
	})
	out, err := lookup.Execute(ctx, []byte(`{"recommend":true,"keyword":"耳机","use_cases":["通勤"]}`))
	if err != nil {
		t.Fatalf("execute tool: %v", err)
	}
	result, _ := out.(map[string]any)
	details, ok := result["product_details"].([]map[string]any)
	if !ok || len(details) != 1 {
		t.Fatalf("expected product_details enrichment, got %#v", result["product_details"])
	}
	if details[0]["sku"] != "SKU-ANC-PRO" || fake.gotQuery == "" || len(fake.gotSKUs) != 1 || fake.gotSKUs[0] != "SKU-ANC-PRO" {
		t.Fatalf("unexpected enrichment: details=%#v query=%q skus=%v", details, fake.gotQuery, fake.gotSKUs)
	}
}
