package boot

import (
	"context"

	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/google/uuid"
)

// catalogKnowledgeAdapter bridges knowledge.Service to ecommerce.CatalogKnowledge
// without introducing an ecommerce -> knowledge package dependency.
type catalogKnowledgeAdapter struct {
	svc *knowledge.Service
}

func (a catalogKnowledgeAdapter) SearchProductDetails(ctx context.Context, workspaceID uuid.UUID, query string, skus []string, topK int) ([]ecommerce.ProductDetailSnippet, error) {
	if a.svc == nil {
		return nil, nil
	}
	hits, err := a.svc.SearchProductDetails(ctx, workspaceID, query, skus, topK)
	if err != nil {
		return nil, err
	}
	out := make([]ecommerce.ProductDetailSnippet, 0, len(hits))
	for _, hit := range hits {
		out = append(out, ecommerce.ProductDetailSnippet{
			SKU:     hit.SKU,
			Title:   hit.Title,
			Content: hit.Content,
			Score:   hit.Score,
		})
	}
	return out, nil
}
