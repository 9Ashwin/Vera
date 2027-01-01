package ecommerce

import (
	"context"

	"github.com/google/uuid"
)

// ProductDetailSnippet is one product-detail knowledge chunk retrieved for candidate SKUs.
type ProductDetailSnippet struct {
	SKU     string  `json:"sku"`
	Title   string  `json:"title"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

// CatalogKnowledge retrieves product-detail knowledge scoped to candidate SKUs.
// Implementations must never fabricate catalog facts; live prices and stock always
// come from the catalog provider.
type CatalogKnowledge interface {
	SearchProductDetails(ctx context.Context, workspaceID uuid.UUID, query string, skus []string, topK int) ([]ProductDetailSnippet, error)
}
