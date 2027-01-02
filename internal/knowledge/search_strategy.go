package knowledge

import (
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultBM25Weight            = 0.55
	defaultVectorWeight          = 0.45
	defaultRuleAdjacentWindow    = 1
	defaultParentPromoteHits     = 2
	maxAdjacentWindow            = 2
	rrfTotalWeightScale          = 2.2
	expandedRuleMaxRunes         = 1400
	promotedParentDocMaxRunes    = 1600
	promotedParentDocFullAllowed = 1800
)

var (
	strategyExactAnchorRe = regexp.MustCompile(`(?i)\b(?:ORD|GLB|SF|SKU)-[A-Z0-9-]+\b|\d+\s*(?:天|小时|元|日|%|折|days?|hours?|hrs?)`)
	strategyFillerRe      = regexp.MustCompile(`(?:请问|你好|您好|麻烦|帮我|我想问下?|想问一下|可以吗|怎么处理|怎么办|是什么|有哪些|一下|吗|呢|啊|呀)`)
)

// SearchStrategy controls dual-query hybrid retrieval, dynamic RRF weighting,
// rule-document adjacent-chunk expansion, and parent-document promotion.
type SearchStrategy struct {
	Mode                      string   `json:"mode"` // auto | fixed | custom
	KeywordQuery              string   `json:"keyword_query"`
	SemanticQuery             string   `json:"semantic_query"`
	BM25Weight                float64  `json:"bm25_weight"`
	VectorWeight              float64  `json:"vector_weight"`
	TopK                      int      `json:"top_k"`
	Categories                []string `json:"categories,omitempty"`
	RuleAdjacentWindow        int      `json:"rule_adjacent_window"`
	ParentPromoteHitThreshold int      `json:"parent_promote_hit_threshold"`
}

// SearchTiming captures per-stage execution latencies in milliseconds.
type SearchTiming struct {
	StrategyMs  int64 `json:"strategy_ms"`
	BM25Ms      int64 `json:"bm25_ms"`
	VectorMs    int64 `json:"vector_ms"`
	FusionMs    int64 `json:"fusion_ms"`
	RerankMs    int64 `json:"rerank_ms"`
	ExpansionMs int64 `json:"expansion_ms"`
	TotalMs     int64 `json:"total_ms"`
}

// SearchExecutionResult bundles retrieved hits alongside the validated strategy,
// normalization warnings, stage latencies, and structural expansion counts.
type SearchExecutionResult struct {
	Query                string         `json:"query"`
	Strategy             SearchStrategy `json:"strategy"`
	Warnings             []string       `json:"warnings,omitempty"`
	Timing               SearchTiming   `json:"timing"`
	Hits                 []SearchHit    `json:"hits"`
	ParentPromotedDocs   int            `json:"parent_promoted_docs"`
	AdjacentExpandedHits int            `json:"adjacent_expanded_hits"`
	RerankOutcome        string         `json:"rerank_outcome,omitempty"`
}

// BuildAutoSearchStrategy derives a dual-query SearchStrategy tuned to exact-anchor
// vs colloquial symptom queries with rule-doc adjacent expansion and parent promotion enabled.
func BuildAutoSearchStrategy(query string, topK int, categories []string) SearchStrategy {
	q := strings.TrimSpace(query)
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	kwQuery := buildKeywordQuery(q)
	bm25W, vecW := defaultBM25Weight, defaultVectorWeight
	if strategyExactAnchorRe.MatchString(q) {
		bm25W, vecW = 0.65, 0.35
	} else if utf8.RuneCountInString(q) >= 14 && !strings.ContainsAny(q, "0123456789") {
		bm25W, vecW = 0.45, 0.55
	}
	return SearchStrategy{
		Mode:                      "auto",
		KeywordQuery:              kwQuery,
		SemanticQuery:             q,
		BM25Weight:                bm25W,
		VectorWeight:              vecW,
		TopK:                      topK,
		Categories:                normalizeCategoryFilter(categories),
		RuleAdjacentWindow:        defaultRuleAdjacentWindow,
		ParentPromoteHitThreshold: defaultParentPromoteHits,
	}
}

// BuildFixedBaselineStrategy returns the legacy single-query, fixed-weight baseline strategy
// without rule-doc adjacent expansion or parent-document promotion for side-by-side comparison.
func BuildFixedBaselineStrategy(query string, topK int, categories []string) SearchStrategy {
	q := strings.TrimSpace(query)
	if topK <= 0 || topK > 10 {
		topK = 4
	}
	return SearchStrategy{
		Mode:                      "fixed",
		KeywordQuery:              q,
		SemanticQuery:             q,
		BM25Weight:                defaultBM25Weight,
		VectorWeight:              defaultVectorWeight,
		TopK:                      topK,
		Categories:                normalizeCategoryFilter(categories),
		RuleAdjacentWindow:        0,
		ParentPromoteHitThreshold: 0,
	}
}

// ValidateSearchStrategy deterministically sanitizes and normalizes a SearchStrategy.
func ValidateSearchStrategy(rawQuery string, in SearchStrategy) (SearchStrategy, []string) {
	var warnings []string
	out := in
	q := strings.TrimSpace(rawQuery)
	out.Mode = strings.ToLower(strings.TrimSpace(out.Mode))
	switch out.Mode {
	case "auto", "fixed", "custom":
	default:
		out.Mode = "custom"
	}
	if out.TopK <= 0 || out.TopK > 10 {
		if out.TopK != 0 {
			warnings = append(warnings, "top_k clamped to valid range 1..10")
		}
		out.TopK = min(max(out.TopK, 4), 10)
	}
	out.KeywordQuery = strings.TrimSpace(out.KeywordQuery)
	if out.KeywordQuery == "" {
		out.KeywordQuery = q
	}
	out.SemanticQuery = strings.TrimSpace(out.SemanticQuery)
	if out.SemanticQuery == "" {
		out.SemanticQuery = q
	}
	if out.BM25Weight < 0 || math.IsNaN(out.BM25Weight) {
		out.BM25Weight = 0
		warnings = append(warnings, "negative bm25_weight clamped to 0")
	}
	if out.VectorWeight < 0 || math.IsNaN(out.VectorWeight) {
		out.VectorWeight = 0
		warnings = append(warnings, "negative vector_weight clamped to 0")
	}
	sum := out.BM25Weight + out.VectorWeight
	if sum <= 0 {
		out.BM25Weight = defaultBM25Weight
		out.VectorWeight = defaultVectorWeight
		warnings = append(warnings, "weights defaulted to 0.55/0.45")
	} else {
		out.BM25Weight = math.Round((out.BM25Weight/sum)*1000) / 1000
		out.VectorWeight = math.Round((1.0-out.BM25Weight)*1000) / 1000
	}
	if out.RuleAdjacentWindow < 0 {
		out.RuleAdjacentWindow = 0
		warnings = append(warnings, "rule_adjacent_window clamped to 0")
	}
	if out.RuleAdjacentWindow > maxAdjacentWindow {
		out.RuleAdjacentWindow = maxAdjacentWindow
		warnings = append(warnings, "rule_adjacent_window clamped to 2")
	}
	if out.ParentPromoteHitThreshold < 0 {
		out.ParentPromoteHitThreshold = 0
	}
	out.Categories = normalizeCategoryFilter(out.Categories)
	return out, warnings
}

func buildKeywordQuery(q string) string {
	stripped := strings.TrimSpace(strategyFillerRe.ReplaceAllString(q, " "))
	stripped = strings.Join(strings.Fields(stripped), " ")
	if utf8.RuneCountInString(stripped) >= 2 {
		return stripped
	}
	return q
}

// fuseWeightedRRF merges BM25 and vector rankings using normalized dynamic weights scaled to match
// Vera's established RRF score magnitude so downstream rerankers stay calibrated.
func fuseWeightedRRF(bm25Hits, vecHits []SearchHit, topK int, bm25Weight, vectorWeight float64) []SearchHit {
	const rrfK = 60.0
	wSum := bm25Weight + vectorWeight
	if wSum <= 0 {
		bm25Weight, vectorWeight, wSum = defaultBM25Weight, defaultVectorWeight, 1.0
	}
	wBM25 := (bm25Weight / wSum) * rrfTotalWeightScale
	wVec := (vectorWeight / wSum) * rrfTotalWeightScale

	type acc struct {
		hit      SearchHit
		rrfScore float64
		hasBM25  bool
		hasVec   bool
		vecScore float64
	}
	byChunk := make(map[uuid.UUID]*acc, len(bm25Hits)+len(vecHits))
	for rank, h := range bm25Hits {
		byChunk[h.ChunkID] = &acc{
			hit:      h,
			hasBM25:  true,
			rrfScore: wBM25 / (rrfK + float64(rank+1)),
		}
	}
	for rank, h := range vecHits {
		if a, ok := byChunk[h.ChunkID]; ok {
			a.hasVec = true
			a.vecScore = h.Score
			a.rrfScore += wVec / (rrfK + float64(rank+1))
		} else {
			byChunk[h.ChunkID] = &acc{
				hit:      h,
				hasVec:   true,
				vecScore: h.Score,
				rrfScore: wVec / (rrfK + float64(rank+1)),
			}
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

func countHitsPerDoc(hits []SearchHit) map[uuid.UUID]int {
	counts := make(map[uuid.UUID]int, len(hits))
	for _, h := range hits {
		if h.DocID != uuid.Nil {
			counts[h.DocID]++
		}
	}
	return counts
}

// ExecuteSearchStrategy runs dual-query retrieval, weighted RRF fusion, optional Cross-Encoder reranking
// (preserving strict AllBelowThreshold abstention), parent-doc promotion, and rule-doc adjacent expansion.
func (s *Service) ExecuteSearchStrategy(
	ctx context.Context,
	workspaceID uuid.UUID,
	rawQuery string,
	in SearchStrategy,
) (SearchExecutionResult, error) {
	totalStart := time.Now()
	q := strings.TrimSpace(rawQuery)
	stratStart := time.Now()
	strategy, warnings := ValidateSearchStrategy(q, in)
	res := SearchExecutionResult{
		Query:    q,
		Strategy: strategy,
		Warnings: warnings,
		Hits:     []SearchHit{},
		Timing: SearchTiming{
			StrategyMs: time.Since(stratStart).Milliseconds(),
		},
	}
	if q == "" {
		res.Timing.TotalMs = time.Since(totalStart).Milliseconds()
		return res, nil
	}

	includeProductDetails := categoriesIncludeProductKnowledge(strategy.Categories)
	candidateLimit := max(strategy.TopK*3, 12)
	var (
		bm25Hits, vecHits []SearchHit
		bm25Ms, vecMs     int64
		wg                sync.WaitGroup
	)
	wg.Go(func() {
		t0 := time.Now()
		bm25Hits = s.searchBM25(ctx, workspaceID, strategy.KeywordQuery, candidateLimit, strategy.Categories)
		if !includeProductDetails {
			bm25Hits = excludeProductKnowledgeHits(bm25Hits)
		}
		bm25Ms = time.Since(t0).Milliseconds()
	})
	wg.Go(func() {
		t0 := time.Now()
		vecHits = s.searchVector(ctx, workspaceID, strategy.SemanticQuery, candidateLimit, strategy.Categories)
		if !includeProductDetails {
			vecHits = excludeProductKnowledgeHits(vecHits)
		}
		vecMs = time.Since(t0).Milliseconds()
	})
	wg.Wait()
	res.Timing.BM25Ms = bm25Ms
	res.Timing.VectorMs = vecMs

	if len(bm25Hits) > 0 || len(vecHits) > 0 {
		fusionStart := time.Now()
		stage1Limit := max(strategy.TopK*2, 8)
		if s.reranker.Enabled() {
			stage1Limit = max(strategy.TopK*3, 12)
		}
		fused := fuseWeightedRRF(bm25Hits, vecHits, stage1Limit, strategy.BM25Weight, strategy.VectorWeight)
		res.Timing.FusionMs = time.Since(fusionStart).Milliseconds()
		if len(fused) > 0 {
			ranked := fused
			if s.reranker.Enabled() && !shouldSkipExternalRerank(q) {
				r0 := time.Now()
				rRes := s.reranker.RerankDetailed(ctx, q, fused, max(strategy.TopK*2, strategy.TopK))
				res.Timing.RerankMs = time.Since(r0).Milliseconds()
				res.RerankOutcome = string(rRes.Outcome)
				switch rRes.Outcome {
				case RerankOutcomeAllBelowThreshold:
					res.Hits = nil
					res.Timing.TotalMs = time.Since(totalStart).Milliseconds()
					return res, nil
				case RerankOutcomeOK, RerankOutcomeThresholdDegraded, RerankOutcomeFallbackTop1:
					ranked = rRes.Hits
				}
			}
			expStart := time.Now()
			docCounts := countHitsPerDoc(ranked)
			diverse := applyAuthorityAndDiversity(ranked, strategy.TopK, defaultMMRLambda)
			diverse = mergeAdjacentHits(diverse, defaultMergedHitMaxRunes)
			diverse = s.hydrateFAQAnswers(ctx, workspaceID, diverse)
			var promoted, expanded int
			diverse, promoted, expanded = s.applyStructuralExpansion(ctx, workspaceID, diverse, docCounts, strategy)
			res.ParentPromotedDocs = promoted
			res.AdjacentExpandedHits = expanded
			res.Timing.ExpansionMs = time.Since(expStart).Milliseconds()
			res.Hits = diverse
			res.Timing.TotalMs = time.Since(totalStart).Milliseconds()
			return res, nil
		}
	}

	fallbackHits, err := s.searchBigramFallback(ctx, workspaceID, q, max(strategy.TopK*2, 8), strategy.Categories)
	if err != nil {
		return res, err
	}
	if !includeProductDetails {
		fallbackHits = excludeProductKnowledgeHits(fallbackHits)
	}
	expStart := time.Now()
	docCounts := countHitsPerDoc(fallbackHits)
	fallbackHits = applyAuthorityAndDiversity(fallbackHits, strategy.TopK, defaultMMRLambda)
	fallbackHits = mergeAdjacentHits(fallbackHits, defaultMergedHitMaxRunes)
	fallbackHits = s.hydrateFAQAnswers(ctx, workspaceID, fallbackHits)
	var promoted, expanded int
	fallbackHits, promoted, expanded = s.applyStructuralExpansion(ctx, workspaceID, fallbackHits, docCounts, strategy)
	res.ParentPromotedDocs = promoted
	res.AdjacentExpandedHits = expanded
	res.Timing.ExpansionMs = time.Since(expStart).Milliseconds()
	res.Hits = fallbackHits
	res.Timing.TotalMs = time.Since(totalStart).Milliseconds()
	return res, nil
}

func (s *Service) applyStructuralExpansion(
	ctx context.Context,
	workspaceID uuid.UUID,
	hits []SearchHit,
	docCounts map[uuid.UUID]int,
	strategy SearchStrategy,
) ([]SearchHit, int, int) {
	if s.queries == nil || len(hits) == 0 {
		return hits, 0, 0
	}
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	promotedDocs := make(map[uuid.UUID]bool)
	expandedCount := 0
	const shortChunkRuneThreshold = 260

	for i := range hits {
		h := &hits[i]
		if h.DocKind == DocKindFAQ || h.DocID == uuid.Nil {
			continue
		}
		if strategy.ParentPromoteHitThreshold > 0 && docCounts[h.DocID] >= strategy.ParentPromoteHitThreshold {
			if promotedDocs[h.DocID] {
				continue
			}
			doc, err := s.queries.GetKnowledgeDocByID(ctx, sqlc.GetKnowledgeDocByIDParams{
				ID:          pgtype.UUID{Bytes: h.DocID, Valid: true},
				WorkspaceID: wsUUID,
			})
			if err == nil && (!doc.ExpiresAt.Valid || doc.ExpiresAt.Time.After(time.Now())) {
				full := strings.TrimSpace(doc.Content)
				if full != "" {
					if utf8.RuneCountInString(full) <= promotedParentDocFullAllowed {
						h.Content = full
					} else {
						h.Content, _ = truncateRunes(full, promotedParentDocMaxRunes)
					}
					promotedDocs[h.DocID] = true
					continue
				}
			}
		}

		if h.ChunkIndex < 0 {
			continue
		}
		isRuleExpand := h.DocKind == DocKindRule && strategy.RuleAdjacentWindow > 0
		isShortExpand := utf8.RuneCountInString(strings.TrimSpace(h.Content)) < shortChunkRuneThreshold
		if !isRuleExpand && !isShortExpand {
			continue
		}
		win := strategy.RuleAdjacentWindow
		if win <= 0 {
			win = 1
		}
		lo := int32(max(h.ChunkIndex-win, 0))
		hi := int32(h.ChunkIndex + win)
		adj, err := s.queries.ListAdjacentKnowledgeChunks(ctx, sqlc.ListAdjacentKnowledgeChunksParams{
			DocID:        pgtype.UUID{Bytes: h.DocID, Valid: true},
			WorkspaceID:  wsUUID,
			ChunkIndex:   lo,
			ChunkIndex_2: hi,
		})
		if err != nil || len(adj) <= 1 {
			continue
		}
		merged := ""
		for _, c := range adj {
			trimmed := strings.TrimSpace(c.Content)
			if trimmed == "" {
				continue
			}
			merged = joinChunkContent(merged, trimmed)
		}
		if merged != "" && len(merged) > len(h.Content) {
			maxRunes := 900
			if isRuleExpand {
				maxRunes = expandedRuleMaxRunes
			}
			h.Content, _ = truncateRunes(merged, maxRunes)
			expandedCount++
		}
	}
	return hits, len(promotedDocs), expandedCount
}
