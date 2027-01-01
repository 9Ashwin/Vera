package ecommerce

import (
	"testing"

	"github.com/9Ashwin/vera/internal/assistant"
)

func TestCatalogToolHonorsAllFilters(t *testing.T) {
	eng := assistant.NewEngine(nil, nil)
	svc := NewService()
	svc.catalog = []CatalogItem{
		{SKU: "A", PriceCNY: 199, Available: 2, Specs: []string{"USB-C"}},
		{SKU: "B", PriceCNY: 50, Available: 0, Specs: []string{"USB-C"}},
		{SKU: "C", PriceCNY: 200, Available: 5},
	}
	RegisterTools(eng, svc, nil)
	var lookup assistant.Tool
	for _, tool := range eng.BaseTools() {
		if tool.Name() == "query_product_catalog" {
			lookup = tool
		}
	}
	if lookup.Execute == nil || !lookup.ReadOnly {
		t.Fatal("missing read-only catalog tool")
	}
	for _, tc := range []struct {
		args  string
		count int
		first string
	}{
		{`{}`, 3, "A"},
		{`{"recommend":true}`, 2, "A"},
		{`{"recommend":true,"max_total_cny":398,"min_available":2}`, 1, "A"},
		{`{"recommend":true,"max_total_cny":397.99,"min_available":2}`, 0, ""},
		{`{"recommend":true,"max_total_cny":400,"min_available":2,"max_price_cny":198}`, 0, ""},
		{`{"keyword":"usb-c","min_available":2,"max_price_cny":199}`, 1, "A"},
		{`{"sku":"a","min_available":3}`, 0, ""},
		{`{"sku":"B"}`, 1, "B"},
		{`{"keyword":"no-such-item"}`, 0, ""},
		{`{"sku":"missing"}`, 0, ""},
		{`{"max_price_cny":0}`, 0, ""},
		{`{"max_price_cny":198.99,"min_available":1}`, 0, ""},
	} {
		out, err := lookup.Execute(t.Context(), []byte(tc.args))
		if err != nil {
			t.Fatal(err)
		}
		result := out.(map[string]any)
		items := result["items"].([]CatalogItem)
		if items == nil || len(items) != tc.count || result["total"] != tc.count || (tc.count > 0 && items[0].SKU != tc.first) {
			t.Errorf("%s: got %+v", tc.args, result)
		}
	}
	for _, args := range []string{`{"min_available":-1}`, `{"max_price_cny":-1}`} {
		if _, err := lookup.Execute(t.Context(), []byte(args)); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}
