package knowledge

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	labModeStructure       = "structure"
	labModeFixed           = "fixed"
	fixedChunkWindowRunes  = 400
	fixedChunkOverlapRunes = 80
	labDefaultTopK         = 5
	labMaxTopK             = 10
	labContentMaxRunes     = 2000
)

// ChunkPreview describes a single chunk produced by the knowledge chunking lab.
type ChunkPreview struct {
	Index        int    `json:"index"`
	Title        string `json:"title"`
	Content      string `json:"content"`
	RuneCount    int    `json:"rune_count"`
	ApproxTokens int    `json:"approx_tokens"`
}

// LabHit is one retrieval hit returned by an individual retrieval branch in the lab.
type LabHit struct {
	DocID     string  `json:"doc_id"`
	ChunkID   string  `json:"chunk_id"`
	Slug      string  `json:"slug"`
	Title     string  `json:"title"`
	Category  string  `json:"category"`
	DocKind   string  `json:"doc_kind"`
	Content   string  `json:"content"`
	Score     float64 `json:"score"`
	MatchType string  `json:"match_type"`
}

// SearchLabResult compares keyword, vector, and hybrid retrieval branches for the same query.
type SearchLabResult struct {
	Query     string           `json:"query"`
	TopK      int              `json:"top_k"`
	Category  string           `json:"category"`
	Keyword   []LabHit         `json:"keyword"`
	Vector    []LabHit         `json:"vector"`
	Hybrid    []LabHit         `json:"hybrid"`
	LatencyMS map[string]int64 `json:"latency_ms"`
	// RetrievalStatus is always populated so the lab can surface degraded retrieval modes.
	RetrievalStatus RetrievalStatus `json:"retrieval_status"`
}

// NormalizeChunkMode maps a requested preview mode onto "structure" or "fixed".
// Unknown or empty modes fall back to "structure".
func NormalizeChunkMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), labModeFixed) {
		return labModeFixed
	}
	return labModeStructure
}

// PreviewChunks splits a document the same way the indexer would ("structure") or with a
// fixed rune window and overlap ("fixed"), returning per-chunk metadata for the chunking lab.
func PreviewChunks(title, content, docKind, mode string) []ChunkPreview {
	trimmedContent := strings.TrimSpace(content)
	if trimmedContent == "" {
		return []ChunkPreview{}
	}
	trimmedTitle := strings.TrimSpace(title)

	var rawChunks []string
	if NormalizeChunkMode(mode) == labModeFixed {
		rawChunks = splitFixedRuneChunks(trimmedContent, fixedChunkWindowRunes, fixedChunkOverlapRunes)
	} else {
		rawChunks = buildIndexChunks(trimmedTitle, trimmedContent, docKind, nil, nil, "")
	}

	out := make([]ChunkPreview, 0, len(rawChunks))
	for _, chunk := range rawChunks {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		out = append(out, ChunkPreview{
			Index:        len(out),
			Title:        trimmedTitle,
			Content:      chunk,
			RuneCount:    utf8.RuneCountInString(chunk),
			ApproxTokens: approximateTokens(chunk),
		})
	}
	return out
}

func splitFixedRuneChunks(content string, window, overlap int) []string {
	runes := []rune(content)
	if len(runes) == 0 || window <= 0 {
		return nil
	}
	if overlap < 0 || overlap >= window {
		overlap = 0
	}
	step := window - overlap
	chunks := make([]string, 0, (len(runes)+step-1)/step)
	for start := 0; start < len(runes); {
		end := min(start+window, len(runes))
		chunks = append(chunks, string(runes[start:end]))
		if end >= len(runes) {
			break
		}
		start += step
	}
	return chunks
}

// approximateTokens gives a stable, provider-agnostic token estimate:
// each CJK/fullwidth rune counts as one token, ASCII counts as four characters per token.
func approximateTokens(text string) int {
	if text == "" {
		return 0
	}
	cjk, ascii, other := 0, 0, 0
	for _, r := range text {
		switch {
		case isCJKTokenRune(r):
			cjk++
		case r <= 0x7F || unicode.IsSpace(r):
			ascii++
		default:
			other++
		}
	}
	tokens := cjk + other + (ascii+3)/4
	if tokens == 0 {
		tokens = 1
	}
	return tokens
}

func isCJKTokenRune(r rune) bool {
	if isCJK(r) || unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
		return true
	}
	return (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

func normalizeLabTopK(topK int) int {
	if topK <= 0 {
		return labDefaultTopK
	}
	return min(topK, labMaxTopK)
}

func newEmptySearchLabResult() SearchLabResult {
	return SearchLabResult{
		Keyword:   []LabHit{},
		Vector:    []LabHit{},
		Hybrid:    []LabHit{},
		LatencyMS: map[string]int64{"keyword": 0, "vector": 0, "hybrid": 0},
	}
}

// SearchLab runs the keyword, vector, and hybrid retrieval branches independently so the
// retrieval lab can compare hits and latency side by side. Empty queries, nil services,
// and zero workspaces return an empty result without touching the database.
func (s *Service) SearchLab(ctx context.Context, workspaceID uuid.UUID, query string, topK int, category string) (SearchLabResult, error) {
	res := newEmptySearchLabResult()
	res.RetrievalStatus = s.RetrievalStatus()
	query = strings.TrimSpace(query)
	topK = normalizeLabTopK(topK)
	category = strings.TrimSpace(category)
	res.Query = query
	res.TopK = topK
	res.Category = category
	if s == nil || query == "" || workspaceID == uuid.Nil {
		return res, nil
	}

	var cats []string
	if category != "" {
		cats = []string{category}
	}
	includeProductDetails := categoriesIncludeProductKnowledge(cats)

	start := time.Now()
	keywordHits := s.searchBM25(ctx, workspaceID, query, topK, cats)
	if !includeProductDetails {
		keywordHits = excludeProductKnowledgeHits(keywordHits)
	}
	res.LatencyMS["keyword"] = time.Since(start).Milliseconds()
	res.Keyword = toLabHits(keywordHits, topK)

	start = time.Now()
	var vectorHits []SearchHit
	if s.embedder != nil {
		vectorHits = s.searchVector(ctx, workspaceID, query, topK, cats)
		if !includeProductDetails {
			vectorHits = excludeProductKnowledgeHits(vectorHits)
		}
	}
	res.LatencyMS["vector"] = time.Since(start).Milliseconds()
	res.Vector = toLabHits(vectorHits, topK)

	start = time.Now()
	hybridHits, err := s.SearchScoped(ctx, workspaceID, query, topK, cats)
	hybridElapsed := time.Since(start).Milliseconds()
	res.LatencyMS["hybrid"] = hybridElapsed
	if err != nil {
		return res, err
	}
	res.Hybrid = toLabHits(hybridHits, topK)
	return res, nil
}

func toLabHits(hits []SearchHit, limit int) []LabHit {
	if limit <= 0 || len(hits) == 0 {
		return []LabHit{}
	}
	n := min(len(hits), limit)
	out := make([]LabHit, 0, n)
	for _, h := range hits[:n] {
		out = append(out, LabHit{
			DocID:     h.DocID.String(),
			ChunkID:   h.ChunkID.String(),
			Slug:      h.Slug,
			Title:     h.Title,
			Category:  h.Category,
			DocKind:   h.DocKind,
			Content:   truncateLabContent(h.Content, labContentMaxRunes),
			Score:     h.Score,
			MatchType: h.MatchType,
		})
	}
	return out
}

func truncateLabContent(content string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(content) <= maxRunes {
		return content
	}
	runes := []rune(content)
	if maxRunes == 1 {
		return string(runes[:1])
	}
	return string(runes[:maxRunes-1]) + "…"
}
