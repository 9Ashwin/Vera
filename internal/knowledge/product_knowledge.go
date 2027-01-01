package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// ProductKnowledgeCategoryZH is the unified knowledge category for Chinese product-detail documents.
	ProductKnowledgeCategoryZH = "商品详情"
	// ProductKnowledgeCategoryEN is the unified knowledge category for English product-detail documents.
	ProductKnowledgeCategoryEN = "Product Details"

	productKnowledgeOwnerZH     = "商品运营组"
	productKnowledgeOwnerEN     = "Product Operations"
	productKnowledgeLinkedTool  = "query_product_catalog"
	defaultProductKnowledgeTopK = 4
	maxProductKnowledgeTopK     = 8
	productKnowledgePerSKULimit = 2
	productKnowledgeFetchCap    = 10
)

// ProductKnowledgeDocument is a seedable product-detail knowledge document derived from the canonical catalog.
type ProductKnowledgeDocument struct {
	SKU              string
	Slug             string
	Title            string
	Category         string
	DocKind          string
	Content          string
	EntityAliases    []string
	SimilarQuestions []string
	ApplicableScope  string
	LinkedTools      []string
	OwnerName        string
}

// ProductKnowledgeHit is a SKU-filtered product-detail retrieval hit for recommendation tools.
type ProductKnowledgeHit struct {
	SKU     string    `json:"sku"`
	Title   string    `json:"title"`
	Slug    string    `json:"slug"`
	Content string    `json:"content"`
	Score   float64   `json:"score"`
	DocID   uuid.UUID `json:"doc_id,omitempty"`
	ChunkID uuid.UUID `json:"chunk_id,omitempty"`
}

// ProductKnowledgeCategory returns the product-detail knowledge category for locale.
func ProductKnowledgeCategory(locale string) string {
	if isEnglishProductLocale(locale) {
		return ProductKnowledgeCategoryEN
	}
	return ProductKnowledgeCategoryZH
}

// ProductKnowledgeCategories returns every product-detail category so retrieval works across locales.
func ProductKnowledgeCategories() []string {
	return []string{ProductKnowledgeCategoryZH, ProductKnowledgeCategoryEN}
}

func isEnglishProductLocale(locale string) bool {
	lower := strings.ToLower(strings.TrimSpace(locale))
	return lower == "en" || strings.HasPrefix(lower, "en-") || strings.HasPrefix(lower, "en_")
}

// SeedProductKnowledge idempotently seeds localized product-detail chunks derived from
// ecommerce.CanonicalCatalog into the dedicated product_knowledge_chunks table (never the
// generic knowledge_docs/knowledge_chunks tables, so product data cannot skew global BM25
// corpus statistics or leak into policy citations). Existing chunks whose count and content
// already match are skipped so repeated provisioning does not rewrite rows or re-run embeddings.
func (s *Service) SeedProductKnowledge(ctx context.Context, workspaceID uuid.UUID, locale string) error {
	if s == nil || (s.queries == nil && s.pool == nil) || workspaceID == uuid.Nil {
		return nil
	}
	docs := ProductKnowledgeDocuments(locale)
	if len(docs) == 0 {
		return nil
	}
	q := s.queries
	if q == nil && s.pool != nil {
		q = sqlc.New(s.pool)
	}
	if q == nil {
		return nil
	}
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	existingRows, err := q.ListProductKnowledgeChunksByWorkspace(ctx, wsUUID)
	if err != nil {
		return fmt.Errorf("list product knowledge chunks for seed: %w", err)
	}
	existingBySKU := make(map[string][]sqlc.ListProductKnowledgeChunksByWorkspaceRow, len(docs))
	for _, row := range existingRows {
		existingBySKU[row.Sku] = append(existingBySKU[row.Sku], row)
	}
	type pendingProductSeed struct {
		doc    ProductKnowledgeDocument
		chunks []string
	}
	pending := make([]pendingProductSeed, 0, len(docs))
	inputCount := 0
	for _, doc := range docs {
		chunks := buildIndexChunks(doc.Title, doc.Content, doc.DocKind, doc.SimilarQuestions, doc.EntityAliases, doc.ApplicableScope)
		if len(chunks) == 0 {
			continue
		}
		if productKnowledgeChunksMatch(existingBySKU[doc.SKU], doc, chunks) {
			continue
		}
		pending = append(pending, pendingProductSeed{doc: doc, chunks: chunks})
		inputCount += len(chunks)
	}
	if len(pending) == 0 {
		return nil
	}
	embedder := s.embedder
	if embedder == nil {
		embedder = NewEmbedder("", "", "")
	}
	inputs := make([]string, 0, inputCount)
	for _, p := range pending {
		for _, chunk := range p.chunks {
			inputs = append(inputs, p.doc.Title+"\n"+chunk)
		}
	}
	vecs := embedder.EmbedBatch(ctx, inputs)

	var tx pgx.Tx
	if s.pool != nil {
		tx, err = s.pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin product knowledge seed tx: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		q = q.WithTx(tx)
	}
	vecIdx := 0
	for _, p := range pending {
		if err := q.DeleteProductKnowledgeChunksByWorkspaceSKU(ctx, sqlc.DeleteProductKnowledgeChunksByWorkspaceSKUParams{
			WorkspaceID: wsUUID,
			Sku:         p.doc.SKU,
		}); err != nil {
			return fmt.Errorf("delete product knowledge chunks %s: %w", p.doc.SKU, err)
		}
		for i, chunk := range p.chunks {
			if err := q.InsertProductKnowledgeChunk(ctx, sqlc.InsertProductKnowledgeChunkParams{
				WorkspaceID: wsUUID,
				Sku:         p.doc.SKU,
				Title:       p.doc.Title,
				Slug:        p.doc.Slug,
				ChunkIndex:  int32(i),
				Content:     chunk,
				Embedding:   vecs[vecIdx],
			}); err != nil {
				return fmt.Errorf("insert product knowledge chunk %s#%d: %w", p.doc.SKU, i, err)
			}
			vecIdx++
		}
	}
	if tx != nil {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit product knowledge seed: %w", err)
		}
	}
	return nil
}

func productKnowledgeChunksMatch(existing []sqlc.ListProductKnowledgeChunksByWorkspaceRow, desired ProductKnowledgeDocument, chunks []string) bool {
	if len(existing) != len(chunks) {
		return false
	}
	for i, row := range existing {
		if int(row.ChunkIndex) != i ||
			row.Content != chunks[i] ||
			strings.TrimSpace(row.Title) != strings.TrimSpace(desired.Title) ||
			row.Slug != desired.Slug {
			return false
		}
	}
	return true
}

// SearchProductDetails runs hybrid retrieval (BM25 + pgvector RRF) against the dedicated
// product_knowledge_chunks table restricted to candidate SKUs. It returns an empty slice and
// nil error when query or candidate SKUs are empty; retrieval errors are returned wrapped so
// callers can degrade gracefully.
func (s *Service) SearchProductDetails(ctx context.Context, workspaceID uuid.UUID, query string, skus []string, topK int) ([]ProductKnowledgeHit, error) {
	if s == nil {
		return []ProductKnowledgeHit{}, nil
	}
	query = strings.TrimSpace(query)
	candidates := resolveProductKnowledgeCandidates(skus)
	if query == "" || len(candidates) == 0 || workspaceID == uuid.Nil || (s.queries == nil && s.pool == nil) {
		return []ProductKnowledgeHit{}, nil
	}
	topK = normalizeProductKnowledgeTopK(topK)
	fetchTopK := min(max(topK*2, 8), productKnowledgeFetchCap)
	candidateSKUs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidateSKUs = append(candidateSKUs, candidate.SKU)
	}
	bm25Hits, err := s.searchProductKnowledgeBM25(ctx, workspaceID, query, candidateSKUs, fetchTopK)
	if err != nil {
		return nil, fmt.Errorf("search product details bm25: %w", err)
	}
	vecHits, err := s.searchProductKnowledgeVector(ctx, workspaceID, query, candidateSKUs, fetchTopK)
	if err != nil {
		return nil, fmt.Errorf("search product details vector: %w", err)
	}
	fused := fuseProductKnowledgeHits(bm25Hits, vecHits, fetchTopK)
	perSKU := min(productKnowledgePerSKULimit, topK)
	if perSKU < 1 {
		perSKU = 1
	}
	return filterProductKnowledgeHits(fused, skus, perSKU, topK), nil
}

func normalizeProductKnowledgeTopK(topK int) int {
	if topK <= 0 {
		return defaultProductKnowledgeTopK
	}
	if topK > maxProductKnowledgeTopK {
		return maxProductKnowledgeTopK
	}
	return topK
}

type productSKUCandidate struct {
	SKU    string
	tokens []string
}

func resolveProductKnowledgeCandidates(skus []string) []productSKUCandidate {
	if len(skus) == 0 {
		return nil
	}
	catalogByKey := make(map[string]ecommerce.CatalogItem)
	for _, item := range ecommerce.CanonicalCatalog() {
		sku := strings.ToUpper(strings.TrimSpace(item.SKU))
		if sku == "" {
			continue
		}
		catalogByKey[sku] = item
		if core := skuCore(sku); core != "" {
			catalogByKey[core] = item
		}
	}
	seen := make(map[string]bool, len(skus))
	out := make([]productSKUCandidate, 0, len(skus))
	for _, raw := range skus {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		upper := strings.ToUpper(trimmed)
		item, ok := catalogByKey[upper]
		if !ok {
			if core := skuCore(upper); core != "" {
				item, ok = catalogByKey[core]
			}
		}
		if ok {
			sku := strings.ToUpper(strings.TrimSpace(item.SKU))
			if seen[sku] {
				continue
			}
			seen[sku] = true
			tokens := []string{sku, skuCore(sku), item.ItemName}
			if ed, exists := productEditorialBySKU[sku]; exists && ed.enName != "" {
				tokens = append(tokens, ed.enName)
			}
			out = append(out, productSKUCandidate{SKU: sku, tokens: uniqueLowerStrings(tokens...)})
			continue
		}
		if seen[upper] {
			continue
		}
		seen[upper] = true
		out = append(out, productSKUCandidate{SKU: upper, tokens: uniqueLowerStrings(upper, skuCore(upper))})
	}
	return out
}

func skuCore(sku string) string {
	upper := strings.ToUpper(strings.TrimSpace(sku))
	return strings.TrimSpace(strings.TrimPrefix(upper, "SKU-"))
}

func uniqueLowerStrings(items ...string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		lower := strings.ToLower(strings.TrimSpace(item))
		if lower == "" || seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, lower)
	}
	return out
}

// filterProductHitsBySKU is a pure filter over retrieval hits: it resolves each hit to a
// candidate SKU via title/slug/content (chunk content carries the document entity aliases),
// deduplicates repeated chunks, enforces a per-SKU cap, and returns at most maxHits results
// in original rank order. maxHits defaults to 4 and is capped at 8.
func filterProductHitsBySKU(hits []SearchHit, skus []string, perSKULimit, maxHits int) []ProductKnowledgeHit {
	maxHits = normalizeProductKnowledgeTopK(maxHits)
	if perSKULimit <= 0 {
		perSKULimit = productKnowledgePerSKULimit
	}
	candidates := resolveProductKnowledgeCandidates(skus)
	result := make([]ProductKnowledgeHit, 0, min(len(hits), maxHits))
	if len(hits) == 0 || len(candidates) == 0 {
		return result
	}
	seenKeys := make(map[string]bool, len(hits))
	perSKUCount := make(map[string]int, len(candidates))
	for _, hit := range hits {
		if len(result) >= maxHits {
			break
		}
		haystack := strings.ToLower(hit.Title + "\n" + hit.Slug + "\n" + hit.Content + "\n" + hit.ApplicableScope)
		candidate, ok := matchProductCandidate(haystack, candidates)
		if !ok {
			continue
		}
		key := productHitDedupKey(hit)
		if seenKeys[key] {
			continue
		}
		if perSKUCount[candidate.SKU] >= perSKULimit {
			continue
		}
		seenKeys[key] = true
		perSKUCount[candidate.SKU]++
		result = append(result, ProductKnowledgeHit{
			SKU:     candidate.SKU,
			Title:   hit.Title,
			Slug:    hit.Slug,
			Content: hit.Content,
			Score:   hit.Score,
			DocID:   hit.DocID,
			ChunkID: hit.ChunkID,
		})
	}
	return result
}

func matchProductCandidate(haystack string, candidates []productSKUCandidate) (productSKUCandidate, bool) {
	bestIdx := -1
	bestLen := -1
	for i, candidate := range candidates {
		for _, token := range candidate.tokens {
			if token != "" && strings.Contains(haystack, token) && len(token) > bestLen {
				bestLen = len(token)
				bestIdx = i
			}
		}
	}
	if bestIdx < 0 {
		return productSKUCandidate{}, false
	}
	return candidates[bestIdx], true
}

func productHitDedupKey(hit SearchHit) string {
	if hit.ChunkID != uuid.Nil {
		return "chunk:" + hit.ChunkID.String()
	}
	content := strings.ToLower(strings.TrimSpace(hit.Content))
	if hit.DocID != uuid.Nil {
		return "doc:" + hit.DocID.String() + ":" + content
	}
	return "content:" + strings.ToLower(strings.TrimSpace(hit.Title)) + ":" + content
}

// ProductKnowledgeDocuments returns localized product-detail documents for the canonical catalog.
func ProductKnowledgeDocuments(locale string) []ProductKnowledgeDocument {
	return buildProductKnowledgeDocuments(locale, ecommerce.CanonicalCatalog())
}

// buildProductKnowledgeDocuments builds localized product-detail documents for catalog.
func buildProductKnowledgeDocuments(locale string, catalog []ecommerce.CatalogItem) []ProductKnowledgeDocument {
	english := isEnglishProductLocale(locale)
	category := ProductKnowledgeCategory(locale)
	owner := productKnowledgeOwnerZH
	if english {
		owner = productKnowledgeOwnerEN
	}
	docs := make([]ProductKnowledgeDocument, 0, len(catalog))
	for _, item := range catalog {
		sku := strings.TrimSpace(item.SKU)
		if sku == "" {
			continue
		}
		ed, ok := productEditorialBySKU[strings.ToUpper(sku)]
		if !ok {
			ed = fallbackProductEditorial(item)
		}
		enName := strings.TrimSpace(ed.enName)
		if enName == "" {
			enName = strings.TrimSpace(item.ItemName)
		}
		title := fmt.Sprintf("%s（%s）商品详情", item.ItemName, sku)
		content := renderProductKnowledgeZH(item, ed.zh)
		if english {
			title = fmt.Sprintf("%s (%s) Product Details", enName, sku)
			content = renderProductKnowledgeEN(item, enName, ed.en)
		}
		similar := ed.zh.similarQuestions
		if english {
			similar = ed.en.similarQuestions
		}
		docs = append(docs, ProductKnowledgeDocument{
			SKU:              sku,
			Slug:             productKnowledgeSlug(sku, english),
			Title:            title,
			Category:         category,
			DocKind:          DocKindDocument,
			Content:          content,
			EntityAliases:    productKnowledgeAliases(item, ed),
			SimilarQuestions: cleanStringSlice(similar),
			ApplicableScope:  productKnowledgeScope(item, english),
			LinkedTools:      []string{productKnowledgeLinkedTool},
			OwnerName:        owner,
		})
	}
	return docs
}

func productKnowledgeSlug(sku string, english bool) string {
	base := "product-" + strings.ToLower(strings.TrimSpace(sku))
	if english {
		return "en-" + base
	}
	return base
}

func productKnowledgeAliases(item ecommerce.CatalogItem, ed productEditorial) []string {
	aliases := []string{item.SKU, skuCore(item.SKU), item.ItemName}
	if ed.enName != "" {
		aliases = append(aliases, ed.enName)
	}
	aliases = append(aliases, ed.aliases...)
	aliases = append(aliases, categoryAliases(item.Category)...)
	return cleanStringSlice(aliases)
}

func categoryAliases(category string) []string {
	raw := strings.TrimSpace(category)
	if raw == "" {
		return nil
	}
	out := []string{raw}
	switch strings.ToLower(raw) {
	case "audio":
		out = append(out, "音频", "影音", "Audio")
	case "desk":
		out = append(out, "桌面", "外设", "Desk")
	case "living":
		out = append(out, "生活", "家居", "Living")
	}
	return out
}

func productKnowledgeScope(item ecommerce.CatalogItem, english bool) string {
	if english {
		return fmt.Sprintf("Applies to SKU %s (%s) product details and pre-sales questions; verify live price, stock and listing status with query_product_catalog", item.SKU, item.ItemName)
	}
	return fmt.Sprintf("仅适用于 SKU %s（%s）的商品详情与售前咨询；价格、库存与上下架状态以 query_product_catalog 实时查询为准", item.SKU, item.ItemName)
}
