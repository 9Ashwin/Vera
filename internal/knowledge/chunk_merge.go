package knowledge

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	minChunkOverlapRunes     = 12
	maxOverlapSearchSpan     = 400
	defaultMergedHitMaxRunes = 1200
	maxChunkMetaPrefixRunes  = 180
)

// buildIndexChunks produces indexable chunks with AIDE alias/scope metadata and heading breadcrumbs
// for rules/documents, or question-only chunks for structured FAQs (full answers are hydrated on retrieval).
// For rules/documents, compact Aliases/Scope metadata is propagated onto every chunk so later sections
// inherit the document's domain vocabulary and applicability boundaries.
func buildIndexChunks(title, content, docKind string, similarQuestions, entityAliases []string, applicableScope string) []string {
	aliases := cleanStringSlice(entityAliases)
	scope := strings.TrimSpace(applicableScope)

	var metaLines []string
	if len(aliases) > 0 {
		metaLines = append(metaLines, "Aliases: "+strings.Join(aliases, ", "))
	}
	if scope != "" {
		metaLines = append(metaLines, "Scope: "+scope)
	}
	metaPrefix := strings.Join(metaLines, "\n")

	if normalizeDocKind(docKind) == DocKindFAQ {
		var sb strings.Builder
		fmt.Fprintf(&sb, "Standard Question: %s\n", strings.TrimSpace(title))
		if len(similarQuestions) > 0 {
			sb.WriteString("Similar Questions:\n")
			for _, q := range similarQuestions {
				if trimmed := strings.TrimSpace(q); trimmed != "" {
					fmt.Fprintf(&sb, "- %s\n", trimmed)
				}
			}
		}
		if metaPrefix != "" {
			sb.WriteString(metaPrefix + "\n")
		}
		return chunkMarkdownWithBreadcrumbs(title, strings.TrimSpace(sb.String()))
	}

	chunks := chunkMarkdownWithBreadcrumbs(title, content)
	if metaPrefix != "" && len(chunks) > 0 {
		capped := clipMetaPrefix(metaPrefix, maxChunkMetaPrefixRunes)
		for i := range chunks {
			chunks[i] = capped + "\n" + chunks[i]
		}
	}
	return chunks
}

func clipMetaPrefix(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	clipped := strings.TrimRightFunc(string(r[:maxRunes]), func(ch rune) bool {
		return unicode.IsSpace(ch) || ch == ',' || ch == '，'
	})
	if clipped == "" {
		return string(r[:maxRunes])
	}
	return clipped
}

// chunkMarkdownWithBreadcrumbs splits Markdown into semantic chunks (~600 runes) while
// preserving parent heading breadcrumbs (# Title > ## Section) and ~100-rune sliding overlap
// across consecutive chunks in the same section.
func chunkMarkdownWithBreadcrumbs(docTitle, content string) []string {
	const (
		maxChunkRunes = 600
		overlapRunes  = 100
	)
	parts := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n")
	var chunks []string
	var cur strings.Builder
	activeHeading := ""

	flush := func(nextOverlap string) {
		body := strings.TrimSpace(cur.String())
		if body == "" {
			cur.Reset()
			return
		}
		breadcrumb := strings.TrimSpace(docTitle)
		if activeHeading != "" && !strings.HasPrefix(body, "#") {
			if breadcrumb != "" {
				breadcrumb = breadcrumb + " > " + activeHeading
			} else {
				breadcrumb = activeHeading
			}
		}
		if breadcrumb != "" && !strings.HasPrefix(body, "[") {
			chunks = append(chunks, "["+breadcrumb+"]\n"+body)
		} else {
			chunks = append(chunks, body)
		}
		cur.Reset()
		if nextOverlap != "" {
			cur.WriteString(nextOverlap)
		}
	}

	tailRunes := func(s string, n int) string {
		r := []rune(strings.TrimSpace(s))
		if len(r) <= n {
			return string(r)
		}
		return string(r[len(r)-n:])
	}

	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "#") {
			if cur.Len() > 0 {
				flush("")
			}
			firstLine, _, _ := strings.Cut(p, "\n")
			activeHeading = strings.TrimSpace(strings.TrimLeft(firstLine, "#"))
		}
		if len([]rune(cur.String()))+len([]rune(p)) > maxChunkRunes && cur.Len() > 0 {
			ov := tailRunes(cur.String(), overlapRunes)
			flush(ov)
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	if cur.Len() > 0 {
		flush("")
	}
	if len(chunks) == 0 {
		chunks = append(chunks, strings.TrimSpace(content))
	}
	return chunks
}

// joinChunkContent merges adjacent chunks from the same document without duplicating leading
// Aliases/Scope/[Breadcrumb] prefixes, exact contained passages, or sliding-window overlaps.
func joinChunkContent(first, second string) string {
	a := strings.TrimSpace(first)
	b := strings.TrimSpace(second)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}

	cleanB := stripContinuationPrefix(b)
	if cleanB == "" {
		cleanB = b
	}

	if strings.Contains(a, cleanB) {
		return a
	}
	if strings.Contains(cleanB, a) {
		return cleanB
	}

	if ov := findSuffixPrefixOverlap(a, cleanB, minChunkOverlapRunes, maxOverlapSearchSpan); ov > 0 {
		tail := string([]rune(cleanB)[ov:])
		if tail == "" {
			return a
		}
		return a + tail
	}

	return a + "\n\n" + cleanB
}

func stripContinuationPrefix(text string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" ||
			strings.HasPrefix(trimmed, "Aliases: ") ||
			strings.HasPrefix(trimmed, "Scope: ") ||
			isBreadcrumbLine(trimmed) {
			i++
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines[i:], "\n"))
}

func isBreadcrumbLine(line string) bool {
	if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
		return false
	}
	if strings.Contains(line, "](") {
		return false
	}
	inner := strings.TrimSpace(line[1 : len(line)-1])
	return inner != "" && utf8.RuneCountInString(line) <= 120
}

func findSuffixPrefixOverlap(first, second string, minOverlap, maxSpan int) int {
	r1 := []rune(first)
	r2 := []rune(second)
	if len(r1) > maxSpan {
		r1 = r1[len(r1)-maxSpan:]
	}
	if len(r2) > maxSpan {
		r2 = r2[:maxSpan]
	}
	limit := min(len(r1), len(r2))
	for k := limit; k >= minOverlap; k-- {
		if slices.Equal(r1[len(r1)-k:], r2[:k]) {
			return k
		}
	}
	return 0
}

type indexedSearchHit struct {
	pos int
	hit SearchHit
}

// mergeAdjacentHits coalesces contiguous chunks belonging to the same non-FAQ document
// using overlap-aware stitching while preserving rank order and keeping non-adjacent
// sections or FAQs as distinct hits.
func mergeAdjacentHits(hits []SearchHit, maxRunes int) []SearchHit {
	if len(hits) <= 1 {
		return hits
	}
	if maxRunes <= 0 {
		maxRunes = defaultMergedHitMaxRunes
	}

	byDoc := make(map[uuid.UUID][]indexedSearchHit)
	var out []indexedSearchHit

	for pos, h := range hits {
		if h.DocID == uuid.Nil || normalizeDocKind(h.DocKind) == DocKindFAQ || h.ChunkIndex < 0 {
			out = append(out, indexedSearchHit{pos: pos, hit: h})
			continue
		}
		byDoc[h.DocID] = append(byDoc[h.DocID], indexedSearchHit{pos: pos, hit: h})
	}

	for _, group := range byDoc {
		if len(group) == 1 {
			out = append(out, group[0])
			continue
		}

		// Sort ascending by ChunkIndex (tie-break higher Score first for duplicate indices).
		slices.SortFunc(group, func(a, b indexedSearchHit) int {
			if c := cmp.Compare(a.hit.ChunkIndex, b.hit.ChunkIndex); c != 0 {
				return c
			}
			return cmp.Compare(b.hit.Score, a.hit.Score)
		})

		// Deduplicate identical ChunkIndex entries within the same doc.
		dedup := make([]indexedSearchHit, 0, len(group))
		for _, item := range group {
			if len(dedup) > 0 && dedup[len(dedup)-1].hit.ChunkIndex == item.hit.ChunkIndex {
				if item.pos < dedup[len(dedup)-1].pos {
					dedup[len(dedup)-1].pos = item.pos
				}
				continue
			}
			dedup = append(dedup, item)
		}

		// Group into contiguous ChunkIndex runs (chunk_index increases by 1).
		start := 0
		for start < len(dedup) {
			end := start + 1
			for end < len(dedup) && dedup[end].hit.ChunkIndex == dedup[end-1].hit.ChunkIndex+1 {
				end++
			}
			run := dedup[start:end]
			if len(run) == 1 {
				out = append(out, run[0])
			} else {
				merged := coalesceChunkRun(run, maxRunes)
				minPos := run[0].pos
				for _, r := range run[1:] {
					if r.pos < minPos {
						minPos = r.pos
					}
				}
				out = append(out, indexedSearchHit{pos: minPos, hit: merged})
			}
			start = end
		}
	}

	slices.SortFunc(out, func(a, b indexedSearchHit) int {
		return cmp.Compare(a.pos, b.pos)
	})

	result := make([]SearchHit, len(out))
	for i, item := range out {
		result[i] = item.hit
	}
	return result
}

func coalesceChunkRun(run []indexedSearchHit, maxRunes int) SearchHit {
	best := run[0].hit
	mergedContent := strings.TrimSpace(run[0].hit.Content)
	for _, r := range run[1:] {
		mergedContent = joinChunkContent(mergedContent, r.hit.Content)
		if r.hit.Score > best.Score {
			best.Score = r.hit.Score
			best.ChunkID = r.hit.ChunkID
			best.MatchType = r.hit.MatchType
		}
	}
	best.ChunkIndex = run[0].hit.ChunkIndex
	best.Content, _ = truncateRunes(mergedContent, maxRunes)
	return best
}

func (s *Service) expandShortDocumentChunks(ctx context.Context, workspaceID uuid.UUID, hits []SearchHit) []SearchHit {
	const (
		shortChunkRuneThreshold = 260
		expandedMaxRunes        = 900
	)
	if s.queries == nil || len(hits) == 0 {
		return hits
	}
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	for i := range hits {
		h := &hits[i]
		if h.DocKind == DocKindFAQ || h.DocID == uuid.Nil || h.ChunkIndex < 0 {
			continue
		}
		if utf8.RuneCountInString(strings.TrimSpace(h.Content)) >= shortChunkRuneThreshold {
			continue
		}
		lo := int32(max(h.ChunkIndex-1, 0))
		hi := int32(h.ChunkIndex + 1)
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
		if merged != "" {
			h.Content, _ = truncateRunes(merged, expandedMaxRunes)
		}
	}
	return hits
}
