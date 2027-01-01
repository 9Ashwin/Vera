package ecommerce

import "strings"

func catalogWantsProductDetails(in queryCatalogInput) bool {
	return in.Recommend || in.SKU != "" || in.Keyword != "" || len(in.UseCases) > 0 || len(in.HardConstraints) > 0 || len(in.SoftPreferences) > 0
}

func catalogDetailSKUs(items []CatalogItem) []string {
	skus := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		sku := strings.ToUpper(strings.TrimSpace(it.SKU))
		if sku == "" {
			continue
		}
		if _, dup := seen[sku]; dup {
			continue
		}
		seen[sku] = struct{}{}
		skus = append(skus, sku)
	}
	return skus
}

func catalogDetailQuery(in queryCatalogInput, recentUserQuery string) string {
	parts := make([]string, 0, 8)
	add := func(values ...string) {
		for _, v := range values {
			if trimmed := strings.Join(strings.Fields(v), " "); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
	}
	add(in.Keyword, strings.TrimSpace(recentUserQuery))
	add(in.UseCases...)
	add(in.HardConstraints...)
	add(in.SoftPreferences...)
	add(in.BrandPreferred...)
	add(in.BrandExcluded...)
	if len(parts) == 0 {
		return "商品详情 卖点 适用场景 兼容性 质保"
	}
	return strings.Join(parts, " ")
}

func productDetailMaps(hits []ProductDetailSnippet) []map[string]any {
	out := make([]map[string]any, 0, len(hits))
	for _, hit := range hits {
		content := strings.TrimSpace(hit.Content)
		if runes := []rune(content); len(runes) > 600 {
			content = string(runes[:600]) + "…"
		}
		item := map[string]any{
			"sku":     hit.SKU,
			"title":   hit.Title,
			"content": content,
			"score":   hit.Score,
		}
		out = append(out, item)
	}
	return out
}
