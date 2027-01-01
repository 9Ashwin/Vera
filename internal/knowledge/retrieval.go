package knowledge

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pgvector/pgvector-go"
)

// Search executes two-stage hybrid retrieval across all workspace knowledge categories.
func (s *Service) Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error) {
	return s.SearchScoped(ctx, workspaceID, query, topK, nil)
}

// SearchScoped executes two-stage hybrid retrieval filtered to the specified KB categories (if non-empty),
// followed by MMR deduplication, FAQ full-answer hydration, and short-chunk neighbor expansion.
func (s *Service) SearchScoped(ctx context.Context, workspaceID uuid.UUID, query string, topK int, categories []string) (resultHits []SearchHit, resultErr error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	cleanCats := normalizeCategoryFilter(categories)
	includeProductDetails := categoriesIncludeProductKnowledge(cleanCats)

	ctx, span := telemetry.StartChildObservation(ctx, "hybrid-knowledge-search", "retriever", query, "")
	defer func() {
		titles := make([]string, 0, len(resultHits))
		for _, h := range resultHits {
			titles = append(titles, fmt.Sprintf("%s (%.2f/%s)", h.Title, h.Score, h.MatchType))
		}
		telemetry.FinishChildObservation(span, strings.Join(titles, "; "), resultErr)
		if len(resultHits) > 0 {
			s.recordDocHitsAsync(workspaceID, resultHits)
		}
	}()

	candidateLimit := max(topK*3, 12)
	var bm25Hits, vecHits []SearchHit
	var wg sync.WaitGroup
	wg.Go(func() {
		bm25Hits = s.searchBM25(ctx, workspaceID, query, candidateLimit, cleanCats)
		if !includeProductDetails {
			bm25Hits = excludeProductKnowledgeHits(bm25Hits)
		}
	})
	wg.Go(func() {
		vecHits = s.searchVector(ctx, workspaceID, query, candidateLimit, cleanCats)
		if !includeProductDetails {
			vecHits = excludeProductKnowledgeHits(vecHits)
		}
	})
	wg.Wait()

	if len(bm25Hits) > 0 || len(vecHits) > 0 {
		stage1Limit := max(topK*2, 8)
		if s.reranker.Enabled() {
			stage1Limit = max(topK*3, 12)
		}
		fused := fuseRRF(bm25Hits, vecHits, stage1Limit)
		if len(fused) > 0 {
			ranked := fused
			if s.reranker.Enabled() && len(fused) > 0 && !shouldSkipExternalRerank(query) {
				rCtx, rSpan := telemetry.StartChildObservation(ctx, "cross-encoder-rerank", "retriever", query, "")
				res := s.reranker.RerankDetailed(rCtx, query, fused, max(topK*2, topK))
				switch res.Outcome {
				case RerankOutcomeAllBelowThreshold:
					telemetry.FinishChildObservation(rSpan, string(res.Outcome), nil)
					return nil, nil
				case RerankOutcomeOK, RerankOutcomeThresholdDegraded, RerankOutcomeFallbackTop1:
					rTitles := make([]string, 0, len(res.Hits))
					for _, h := range res.Hits {
						rTitles = append(rTitles, fmt.Sprintf("%s (%.2f)", h.Title, h.Score))
					}
					telemetry.FinishChildObservation(rSpan, fmt.Sprintf("%s: %s", res.Outcome, strings.Join(rTitles, "; ")), nil)
					ranked = res.Hits
				default:
					telemetry.FinishChildObservation(rSpan, "fallback-to-rrf", nil)
				}
			}
			diverse := applyAuthorityAndDiversity(ranked, topK, defaultMMRLambda)
			diverse = mergeAdjacentHits(diverse, defaultMergedHitMaxRunes)
			diverse = s.hydrateFAQAnswers(ctx, workspaceID, diverse)
			diverse = s.expandShortDocumentChunks(ctx, workspaceID, diverse)
			return diverse, nil
		}
	}

	// Final CJK bigram scan safety fallback if database has unembedded legacy chunks.
	fallbackHits, err := s.searchBigramFallback(ctx, workspaceID, query, max(topK*2, 8), cleanCats)
	if err != nil {
		return nil, err
	}
	if !includeProductDetails {
		fallbackHits = excludeProductKnowledgeHits(fallbackHits)
	}
	fallbackHits = applyAuthorityAndDiversity(fallbackHits, topK, defaultMMRLambda)
	fallbackHits = mergeAdjacentHits(fallbackHits, defaultMergedHitMaxRunes)
	fallbackHits = s.hydrateFAQAnswers(ctx, workspaceID, fallbackHits)
	fallbackHits = s.expandShortDocumentChunks(ctx, workspaceID, fallbackHits)
	return fallbackHits, nil
}

func (s *Service) recordDocHitsAsync(workspaceID uuid.UUID, hits []SearchHit) {
	if s.queries == nil || len(hits) == 0 {
		return
	}
	seen := make(map[uuid.UUID]bool, len(hits))
	docIDs := make([]pgtype.UUID, 0, len(hits))
	for _, h := range hits {
		if h.DocID == uuid.Nil || seen[h.DocID] {
			continue
		}
		seen[h.DocID] = true
		docIDs = append(docIDs, pgtype.UUID{Bytes: h.DocID, Valid: true})
	}
	if len(docIDs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.queries.IncrementKnowledgeDocHits(ctx, sqlc.IncrementKnowledgeDocHitsParams{
			WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
			Column2:     docIDs,
		})
	}()
}

func (s *Service) searchBM25(ctx context.Context, workspaceID uuid.UUID, query string, limit int, categories []string) []SearchHit {
	if s.pool == nil {
		return nil
	}
	bm25Query := sanitizeBM25Query(query)
	if bm25Query == "" {
		return nil
	}
	var (
		rows pgxRows
		err  error
	)
	if len(categories) > 0 {
		// sqlc:ignore ParadeDB ||| and pdb.score operators are not parsed by sqlc
		rows, err = s.pool.Query(ctx, `
			SELECT c.id, c.doc_id, c.chunk_index, c.title, d.slug, d.category, d.doc_kind, d.applicable_scope, d.linked_tools, d.version_no, c.content, pdb.score(c.id)::float8
			FROM knowledge_chunks c
			JOIN knowledge_docs d ON d.id = c.doc_id
			WHERE c.workspace_id = $1
			  AND (d.expires_at IS NULL OR d.expires_at > NOW())
			  AND d.category = ANY($4::text[])
			  AND (c.content ||| $2 OR c.title ||| $2)
			ORDER BY pdb.score(c.id) DESC
			LIMIT $3
		`, workspaceID, bm25Query, limit, categories)
	} else {
		// sqlc:ignore ParadeDB ||| and pdb.score operators are not parsed by sqlc
		rows, err = s.pool.Query(ctx, `
			SELECT c.id, c.doc_id, c.chunk_index, c.title, d.slug, d.category, d.doc_kind, d.applicable_scope, d.linked_tools, d.version_no, c.content, pdb.score(c.id)::float8
			FROM knowledge_chunks c
			JOIN knowledge_docs d ON d.id = c.doc_id
			WHERE c.workspace_id = $1
			  AND (d.expires_at IS NULL OR d.expires_at > NOW())
			  AND (c.content ||| $2 OR c.title ||| $2)
			ORDER BY pdb.score(c.id) DESC
			LIMIT $3
		`, workspaceID, bm25Query, limit)
	}
	if err != nil {
		return nil
	}
	defer rows.Close()

	var hits []SearchHit
	for rows.Next() {
		var (
			h              SearchHit
			chunkIdx       int32
			linkedToolsRaw []byte
			versionNo      int32
		)
		if scanErr := rows.Scan(&h.ChunkID, &h.DocID, &chunkIdx, &h.Title, &h.Slug, &h.Category, &h.DocKind, &h.ApplicableScope, &linkedToolsRaw, &versionNo, &h.Content, &h.Score); scanErr == nil {
			if h.Score >= 6.0 {
				h.ChunkIndex = int(chunkIdx)
				h.LinkedTools = parseJSONStringSlice(linkedToolsRaw)
				h.VersionNo = int(versionNo)
				h.MatchType = "keyword"
				hits = append(hits, h)
			}
		}
	}
	return hits
}

type pgxRows interface {
	Next() bool
	Scan(dest ...any) error
	Close()
}

func clampHNSWEfSearch(limit int) int {
	return min(max(limit*4, 64), 200)
}

func (s *Service) withHNSWSearchQueries(ctx context.Context, limit int, fn func(q *sqlc.Queries) error) error {
	if s.pool == nil {
		return fn(s.queries)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fn(s.queries)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	efSearch := clampHNSWEfSearch(limit)
	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL hnsw.ef_search = %d", efSearch)); err != nil {
		return fn(s.queries)
	}
	if _, spErr := tx.Exec(ctx, "SAVEPOINT vera_hnsw_iter"); spErr == nil {
		if _, iterErr := tx.Exec(ctx, "SET LOCAL hnsw.iterative_scan = relaxed_order"); iterErr != nil {
			_, _ = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT vera_hnsw_iter")
		} else {
			_, _ = tx.Exec(ctx, "RELEASE SAVEPOINT vera_hnsw_iter")
		}
	}
	return fn(s.queries.WithTx(tx))
}

func (s *Service) searchVector(ctx context.Context, workspaceID uuid.UUID, query string, limit int, categories []string) []SearchHit {
	if s.queries == nil {
		return nil
	}
	qVec := s.embedder.Embed(ctx, query)
	var hits []SearchHit
	_ = s.withHNSWSearchQueries(ctx, limit, func(q *sqlc.Queries) error {
		if len(categories) > 0 {
			rows, err := q.SearchKnowledgeChunksVectorScoped(ctx, sqlc.SearchKnowledgeChunksVectorScopedParams{
				WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
				Embedding:   qVec,
				Limit:       int32(limit),
				Column4:     categories,
			})
			if err != nil {
				return err
			}
			for _, r := range rows {
				if r.Sim >= 0.48 {
					hits = append(hits, SearchHit{
						ChunkID:         uuid.UUID(r.ID.Bytes),
						DocID:           uuid.UUID(r.DocID.Bytes),
						ChunkIndex:      int(r.ChunkIndex),
						Title:           r.Title,
						Slug:            r.Slug,
						Category:        r.Category,
						DocKind:         r.DocKind,
						ApplicableScope: r.ApplicableScope,
						LinkedTools:     parseJSONStringSlice(r.LinkedTools),
						VersionNo:       int(r.VersionNo),
						Content:         r.Content,
						Score:           r.Sim,
						MatchType:       "semantic",
					})
				}
			}
			return nil
		}
		rows, err := q.SearchKnowledgeChunksVector(ctx, sqlc.SearchKnowledgeChunksVectorParams{
			WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
			Embedding:   qVec,
			Limit:       int32(limit),
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Sim >= 0.48 {
				hits = append(hits, SearchHit{
					ChunkID:         uuid.UUID(r.ID.Bytes),
					DocID:           uuid.UUID(r.DocID.Bytes),
					ChunkIndex:      int(r.ChunkIndex),
					Title:           r.Title,
					Slug:            r.Slug,
					Category:        r.Category,
					DocKind:         r.DocKind,
					ApplicableScope: r.ApplicableScope,
					LinkedTools:     parseJSONStringSlice(r.LinkedTools),
					VersionNo:       int(r.VersionNo),
					Content:         r.Content,
					Score:           r.Sim,
					MatchType:       "semantic",
				})
			}
		}
		return nil
	})
	return hits
}

// fuseRRF merges keyword (BM25) and semantic (pgvector) rankings via Reciprocal Rank Fusion (k=60),
// applying a controlled priority boost for high-confidence structured FAQ matches.
func fuseRRF(bm25Hits, vecHits []SearchHit, topK int) []SearchHit {
	const rrfK = 60.0
	type acc struct {
		hit       SearchHit
		rrfScore  float64
		hasBM25   bool
		hasVec    bool
		bm25Score float64
		vecScore  float64
	}
	byChunk := make(map[uuid.UUID]*acc, len(bm25Hits)+len(vecHits))
	for rank, h := range bm25Hits {
		a := &acc{hit: h, hasBM25: true, bm25Score: h.Score, rrfScore: 1.2 / (rrfK + float64(rank+1))}
		byChunk[h.ChunkID] = a
	}
	for rank, h := range vecHits {
		if a, ok := byChunk[h.ChunkID]; ok {
			a.hasVec = true
			a.vecScore = h.Score
			a.rrfScore += 1.0 / (rrfK + float64(rank+1))
		} else {
			byChunk[h.ChunkID] = &acc{hit: h, hasVec: true, vecScore: h.Score, rrfScore: 1.0 / (rrfK + float64(rank+1))}
		}
	}

	merged := make([]SearchHit, 0, len(byChunk))
	for _, a := range byChunk {
		h := a.hit
		boost := 0.0
		if h.DocKind == DocKindRule {
			boost = 0.012
		} else if h.DocKind == DocKindFAQ && (a.vecScore >= 0.72 || (a.hasBM25 && a.hasVec)) {
			boost = 0.008
		}
		// Normalize RRF into a clear human-readable relevance score (roughly 0..10).
		h.Score = (a.rrfScore + boost) * 260.0
		switch {
		case a.hasBM25 && a.hasVec:
			h.MatchType = "hybrid"
		case a.hasBM25:
			h.MatchType = "keyword"
		default:
			h.MatchType = "semantic"
		}
		merged = append(merged, h)
	}
	slices.SortFunc(merged, func(a, b SearchHit) int {
		return cmp.Compare(b.Score, a.Score)
	})
	if len(merged) > topK {
		merged = merged[:topK]
	}
	return merged
}

func (s *Service) searchBigramFallback(ctx context.Context, workspaceID uuid.UUID, query string, topK int, categories []string) ([]SearchHit, error) {
	if s.queries == nil {
		return nil, nil
	}
	terms := extractSearchTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListKnowledgeChunksForFallback(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("fallback knowledge scan: %w", err)
	}

	var scored []SearchHit
	for _, r := range rows {
		if len(categories) > 0 && !categoryAllowed(r.Category, categories) {
			continue
		}
		h := SearchHit{
			ChunkID:         uuid.UUID(r.ID.Bytes),
			DocID:           uuid.UUID(r.DocID.Bytes),
			ChunkIndex:      int(r.ChunkIndex),
			Title:           r.Title,
			Slug:            r.Slug,
			Category:        r.Category,
			DocKind:         r.DocKind,
			ApplicableScope: r.ApplicableScope,
			LinkedTools:     parseJSONStringSlice(r.LinkedTools),
			VersionNo:       int(r.VersionNo),
			Content:         r.Content,
		}
		haystack := strings.ToLower(h.Title + "\n" + h.Content)
		matches := 0
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				matches++
			}
		}
		if matches > 0 {
			h.Score = float64(matches) / float64(len(terms))
			h.MatchType = "keyword"
			if h.Score >= 0.35 {
				scored = append(scored, h)
			}
		}
	}
	slices.SortFunc(scored, func(a, b SearchHit) int {
		return cmp.Compare(b.Score, a.Score)
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, nil
}

func (s *Service) hydrateFAQAnswers(ctx context.Context, workspaceID uuid.UUID, hits []SearchHit) []SearchHit {
	if s.queries == nil || len(hits) == 0 {
		return hits
	}
	seen := make(map[uuid.UUID]bool)
	docUUIDs := make([]pgtype.UUID, 0)
	for _, h := range hits {
		if h.DocKind != "faq" || h.DocID == uuid.Nil || seen[h.DocID] {
			continue
		}
		seen[h.DocID] = true
		docUUIDs = append(docUUIDs, pgtype.UUID{Bytes: h.DocID, Valid: true})
	}
	if len(docUUIDs) == 0 {
		return hits
	}
	docs, err := s.queries.GetKnowledgeDocsByIDs(ctx, sqlc.GetKnowledgeDocsByIDsParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Column2:     docUUIDs,
	})
	if err != nil || len(docs) == 0 {
		return hits
	}
	byID := make(map[uuid.UUID]sqlc.KnowledgeDoc, len(docs))
	for _, d := range docs {
		byID[uuid.UUID(d.ID.Bytes)] = d
	}
	for i := range hits {
		if hits[i].DocKind != "faq" {
			continue
		}
		if d, ok := byID[hits[i].DocID]; ok {
			hits[i].Content = formatHydratedFAQ(d.Title, d.Content)
		}
	}
	return hits
}

func formatHydratedFAQ(title, answer string) string {
	return fmt.Sprintf("Standard Question: %s\nAnswer:\n%s", strings.TrimSpace(title), strings.TrimSpace(answer))
}

func normalizeCategoryFilter(categories []string) []string {
	if len(categories) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(categories))
	out := make([]string, 0, len(categories))
	for _, c := range categories {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func sanitizeBM25Query(q string) string {
	replacer := strings.NewReplacer(
		":", " ", "(", " ", ")", " ", "[", " ", "]", " ",
		"{", " ", "}", " ", "\"", " ", "'", " ", "?", " ", "？", " ",
		"!", " ", "！", " ", ",", " ", "，", " ", ".", " ", "。", " ",
	)
	return strings.TrimSpace(replacer.Replace(q))
}

func extractSearchTerms(q string) []string {
	clean := strings.ToLower(sanitizeBM25Query(q))
	runes := []rune(clean)
	seen := make(map[string]struct{})
	var terms []string

	for word := range strings.FieldsSeq(clean) {
		if len(word) >= 2 && isASCII(word) {
			if _, ok := seen[word]; !ok {
				seen[word] = struct{}{}
				terms = append(terms, word)
			}
		}
	}

	for i := 0; i+1 < len(runes); i++ {
		if isCJK(runes[i]) && isCJK(runes[i+1]) {
			gram := string(runes[i : i+2])
			if isCJKStopGram(gram) {
				continue
			}
			if _, ok := seen[gram]; !ok {
				seen[gram] = struct{}{}
				terms = append(terms, gram)
			}
		}
	}
	return terms
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func isCJK(r rune) bool {
	return r >= 0x4E00 && r <= 0x9FFF
}

func isCJKStopGram(g string) bool {
	switch g {
	case "请问", "你们", "我们", "怎么", "什么", "可以", "支持", "一下", "帮我", "能否", "是否", "这个", "那个":
		return true
	default:
		return false
	}
}

var _ pgvector.Vector

var (
	fastPathOrderIDRe = regexp.MustCompile(`(?i)\b(?:ORD|GLB|SF)-[A-Z0-9-]+\b`)

	rerankRequiredKeywords = []string{
		"运费", "保价", "差价", "发票", "专票", "普票", "质保", "维修",
		"破损", "少件", "漏发", "错发", "赠品", "拆封", "定制", "储值",
		"预售", "定金", "色差", "颜色", "包邮", "云仓", "合箱", "未成年",
		"投诉", "赔偿", "补偿", "到账", "几天能", "几天到", "几天内", "几天可以", "要几天", "多少天",
		"怎么算", "规则", "政策",
		"warranty", "invoice", "shipping", "damaged", "price", "policy",
		"fee", "days", "how",
	}

	fastPathShortOrderKeywords = []string{
		"不想要", "退了吧", "帮我退", "我要退", "退货退款", "查订单",
	}
)

// shouldSkipExternalRerank bypasses the extra external Cross-Encoder HTTP hop for direct
// single-order actions and short order-disambiguation turns where RRF + inline SOP already suffice.
func shouldSkipExternalRerank(query string) bool {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, kw := range rerankRequiredKeywords {
		if strings.Contains(lower, kw) {
			return false
		}
	}
	runeLen := utf8.RuneCountInString(trimmed)
	if fastPathOrderIDRe.MatchString(trimmed) && runeLen <= 60 {
		return true
	}
	if runeLen <= 32 {
		for _, kw := range fastPathShortOrderKeywords {
			if strings.Contains(lower, kw) {
				return true
			}
		}
	}
	return false
}

func categoriesIncludeProductKnowledge(categories []string) bool {
	if len(categories) == 0 {
		return false
	}
	productCats := ProductKnowledgeCategories()
	for _, category := range categories {
		for _, productCat := range productCats {
			if strings.EqualFold(strings.TrimSpace(category), strings.TrimSpace(productCat)) {
				return true
			}
		}
	}
	return false
}

func excludeProductKnowledgeHits(hits []SearchHit) []SearchHit {
	if len(hits) == 0 {
		return hits
	}
	out := make([]SearchHit, 0, len(hits))
	for _, hit := range hits {
		if isProductKnowledgeCategory(hit.Category) {
			continue
		}
		out = append(out, hit)
	}
	return out
}

func isProductKnowledgeCategory(category string) bool {
	trimmed := strings.TrimSpace(category)
	if trimmed == "" {
		return false
	}
	for _, productCat := range ProductKnowledgeCategories() {
		if strings.EqualFold(trimmed, strings.TrimSpace(productCat)) {
			return true
		}
	}
	return false
}
