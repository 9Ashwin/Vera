package knowledge

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	productKnowledgeBM25MinScore = 3.0
	productKnowledgeVectorMinSim = 0.48
)

// searchProductKnowledgeBM25 queries the dedicated product knowledge BM25 index directly.
// ParadeDB's ||| and pdb.score operators are not parseable by sqlc, so raw SQL is used here.
func (s *Service) searchProductKnowledgeBM25(ctx context.Context, workspaceID uuid.UUID, query string, skus []string, limit int) ([]ProductKnowledgeHit, error) {
	if s == nil || s.pool == nil || len(skus) == 0 || workspaceID == uuid.Nil {
		return nil, nil
	}
	bm25Query := sanitizeBM25Query(query)
	if bm25Query == "" {
		return nil, nil
	}
	// sqlc:ignore ParadeDB ||| and pdb.score operators are not parsed by sqlc
	rows, err := s.pool.Query(ctx, `
		SELECT id, sku, title, slug, chunk_index, content, pdb.score(id)::float8
		FROM product_knowledge_chunks
		WHERE workspace_id = $1
		  AND sku = ANY($3::text[])
		  AND (content ||| $2 OR title ||| $2)
		ORDER BY pdb.score(id) DESC
		LIMIT $4
	`, workspaceID, bm25Query, skus, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []ProductKnowledgeHit
	for rows.Next() {
		var (
			id         pgtype.UUID
			sku        string
			title      string
			slug       string
			chunkIndex int32
			content    string
			score      float64
		)
		if scanErr := rows.Scan(&id, &sku, &title, &slug, &chunkIndex, &content, &score); scanErr != nil {
			return nil, scanErr
		}
		if score < productKnowledgeBM25MinScore {
			continue
		}
		chunkID := uuid.UUID(id.Bytes)
		hits = append(hits, ProductKnowledgeHit{
			SKU:     sku,
			Title:   title,
			Slug:    slug,
			Content: content,
			Score:   score,
			DocID:   chunkID,
			ChunkID: chunkID,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hits, nil
}

func (s *Service) searchProductKnowledgeVector(ctx context.Context, workspaceID uuid.UUID, query string, skus []string, limit int) ([]ProductKnowledgeHit, error) {
	if s == nil || len(skus) == 0 || workspaceID == uuid.Nil || (s.queries == nil && s.pool == nil) {
		return nil, nil
	}
	q := s.queries
	if q == nil {
		q = sqlc.New(s.pool)
	}
	embedder := s.embedder
	if embedder == nil {
		embedder = NewEmbedder("", "", "")
	}
	qVec := embedder.Embed(ctx, query)
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	var hits []ProductKnowledgeHit
	run := func(txq *sqlc.Queries) error {
		rows, err := txq.SearchProductKnowledgeChunksVector(ctx, sqlc.SearchProductKnowledgeChunksVectorParams{
			WorkspaceID: wsUUID,
			Embedding:   qVec,
			Column3:     skus,
			Limit:       int32(limit),
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Sim < productKnowledgeVectorMinSim {
				continue
			}
			chunkID := uuid.UUID(r.ID.Bytes)
			hits = append(hits, ProductKnowledgeHit{
				SKU:     r.Sku,
				Title:   r.Title,
				Slug:    r.Slug,
				Content: r.Content,
				Score:   r.Sim,
				DocID:   chunkID,
				ChunkID: chunkID,
			})
		}
		return nil
	}
	var err error
	if s.queries != nil {
		err = s.withHNSWSearchQueries(ctx, limit, run)
	} else {
		err = run(q)
	}
	if err != nil {
		return nil, err
	}
	return hits, nil
}

// fuseProductKnowledgeHits merges BM25 and vector rankings via Reciprocal Rank Fusion (k=60).
func fuseProductKnowledgeHits(bm25Hits, vecHits []ProductKnowledgeHit, topK int) []ProductKnowledgeHit {
	const rrfK = 60.0
	type acc struct {
		hit      ProductKnowledgeHit
		rrfScore float64
	}
	byChunk := make(map[uuid.UUID]*acc, len(bm25Hits)+len(vecHits))
	for rank, h := range bm25Hits {
		score := 1.2 / (rrfK + float64(rank+1))
		if existing, ok := byChunk[h.ChunkID]; ok {
			existing.rrfScore += score
			continue
		}
		byChunk[h.ChunkID] = &acc{hit: h, rrfScore: score}
	}
	for rank, h := range vecHits {
		score := 1.0 / (rrfK + float64(rank+1))
		if existing, ok := byChunk[h.ChunkID]; ok {
			existing.rrfScore += score
			continue
		}
		byChunk[h.ChunkID] = &acc{hit: h, rrfScore: score}
	}
	merged := make([]ProductKnowledgeHit, 0, len(byChunk))
	for _, a := range byChunk {
		h := a.hit
		h.Score = a.rrfScore * 260.0
		merged = append(merged, h)
	}
	slices.SortFunc(merged, func(a, b ProductKnowledgeHit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.ChunkID.String(), b.ChunkID.String())
	})
	if topK > 0 && len(merged) > topK {
		merged = merged[:topK]
	}
	return merged
}

// filterProductKnowledgeHits keeps only candidate SKU hits, deduplicates repeated chunks,
// enforces a per-SKU cap, and returns at most maxHits results in rank order.
func filterProductKnowledgeHits(hits []ProductKnowledgeHit, skus []string, perSKULimit, maxHits int) []ProductKnowledgeHit {
	maxHits = normalizeProductKnowledgeTopK(maxHits)
	if perSKULimit <= 0 {
		perSKULimit = productKnowledgePerSKULimit
	}
	candidates := resolveProductKnowledgeCandidates(skus)
	allowed := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		allowed[candidate.SKU] = true
	}
	result := make([]ProductKnowledgeHit, 0, min(len(hits), maxHits))
	if len(hits) == 0 || len(allowed) == 0 {
		return result
	}
	seenKeys := make(map[string]bool, len(hits))
	perSKUCount := make(map[string]int, len(allowed))
	for _, hit := range hits {
		if len(result) >= maxHits {
			break
		}
		sku := strings.ToUpper(strings.TrimSpace(hit.SKU))
		if !allowed[sku] {
			continue
		}
		key := productKnowledgeHitDedupKey(hit)
		if seenKeys[key] {
			continue
		}
		if perSKUCount[sku] >= perSKULimit {
			continue
		}
		seenKeys[key] = true
		perSKUCount[sku]++
		hit.SKU = sku
		result = append(result, hit)
	}
	return result
}

func productKnowledgeHitDedupKey(hit ProductKnowledgeHit) string {
	if hit.ChunkID != uuid.Nil {
		return "chunk:" + hit.ChunkID.String()
	}
	content := strings.ToLower(strings.TrimSpace(hit.Content))
	return "content:" + strings.ToLower(strings.TrimSpace(hit.Title)) + ":" + content
}
