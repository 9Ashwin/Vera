package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxReadDocumentRunes = 4000

type searchKnowledgeArgs struct {
	Query          string `json:"query" jsonschema:"Natural language query for store policies, FAQs, or after-sales guidelines"`
	KeywordQuery   string `json:"keyword_query,omitempty" jsonschema:"Optional exact-term BM25 query separating clause numbers or product terms"`
	SemanticQuery  string `json:"semantic_query,omitempty" jsonschema:"Optional natural-language semantic query for vector search"`
	AdjacentWindow *int   `json:"adjacent_window,omitempty" jsonschema:"Optional sibling chunk expansion window (0-2) for rule documents"`
	Category       string `json:"category,omitempty" jsonschema:"Optional category filter within your assigned knowledge scope"`
	TopK           int    `json:"top_k,omitempty" jsonschema:"Maximum results to return (1-8, default 4)"`
}

type readDocumentArgs struct {
	DocID string `json:"doc_id,omitempty" jsonschema:"Document UUID returned by search_knowledge"`
	Slug  string `json:"slug,omitempty" jsonschema:"Document URL slug returned by search_knowledge"`
}

// RegisterTools registers workspace-isolated, profile-scoped read-only knowledge tools on engine.
func RegisterTools(engine *assistant.Engine, svc *Service) {
	if engine == nil || svc == nil {
		return
	}

	engine.RegisterTool(assistant.MustNewTool(
		"search_knowledge",
		"Search official store policies, FAQs, and after-sales handbooks scoped to the active workspace and agent profile.",
		func(ctx context.Context, in searchKnowledgeArgs) (map[string]any, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok || tc.WorkspaceID == uuid.Nil {
				return nil, errors.New("missing workspace turn context")
			}
			q := strings.TrimSpace(in.Query)
			if q == "" {
				return map[string]any{"hits": []any{}, "count": 0}, nil
			}
			topK := in.TopK
			if topK <= 0 || topK > 8 {
				topK = 4
			}

			categories, err := resolveToolCategories(tc.KBCategories, in.Category)
			if err != nil {
				return map[string]any{
					"hits":  []any{},
					"count": 0,
					"note":  err.Error(),
				}, nil
			}

			var (
				hits []SearchHit
			)
			if strings.TrimSpace(in.KeywordQuery) != "" || strings.TrimSpace(in.SemanticQuery) != "" || in.AdjacentWindow != nil {
				strategy := BuildAutoSearchStrategy(q, topK, categories)
				strategy.Mode = "custom"
				if strings.TrimSpace(in.KeywordQuery) != "" {
					strategy.KeywordQuery = strings.TrimSpace(in.KeywordQuery)
				}
				if strings.TrimSpace(in.SemanticQuery) != "" {
					strategy.SemanticQuery = strings.TrimSpace(in.SemanticQuery)
				}
				if in.AdjacentWindow != nil {
					strategy.RuleAdjacentWindow = *in.AdjacentWindow
				}
				execRes, execErr := svc.ExecuteSearchStrategy(ctx, tc.WorkspaceID, q, strategy)
				if execErr != nil {
					return nil, fmt.Errorf("search knowledge: %w", execErr)
				}
				hits = execRes.Hits
			} else {
				hits, err = svc.SearchScoped(ctx, tc.WorkspaceID, q, topK, categories)
				if err != nil {
					return nil, fmt.Errorf("search knowledge: %w", err)
				}
			}

			items := make([]map[string]any, 0, len(hits))
			citations := make([]map[string]any, 0, len(hits))
			for _, h := range hits {
				hitItem := map[string]any{
					"doc_id":   h.DocID.String(),
					"chunk_id": h.ChunkID.String(),
					"title":    h.Title,
					"slug":     h.Slug,
					"category": h.Category,
					"doc_kind": h.DocKind,
					"content":  h.Content,
					"score":    h.Score,
				}
				citItem := map[string]any{
					"doc_id":   h.DocID.String(),
					"chunk_id": h.ChunkID.String(),
					"title":    h.Title,
					"slug":     h.Slug,
					"score":    h.Score,
					"excerpt":  h.Content,
				}
				if h.DocKind != "" {
					citItem["doc_kind"] = h.DocKind
				}
				if h.ApplicableScope != "" {
					hitItem["applicable_scope"] = h.ApplicableScope
					citItem["applicable_scope"] = h.ApplicableScope
				}
				if len(h.LinkedTools) > 0 {
					hitItem["linked_tools"] = h.LinkedTools
					citItem["linked_tools"] = h.LinkedTools
				}
				if h.VersionNo > 0 {
					hitItem["version_no"] = h.VersionNo
					citItem["version_no"] = h.VersionNo
				}
				items = append(items, hitItem)
				citations = append(citations, citItem)
			}
			if len(citations) > 0 {
				if tc.RecordCitations != nil {
					tc.RecordCitations(citations)
				}
				if tc.EmitCustom != nil {
					tc.EmitCustom("CITATIONS", map[string]any{"citations": citations})
				}
			}

			return map[string]any{
				"hits":  items,
				"count": len(items),
			}, nil
		},
	))

	engine.RegisterTool(assistant.MustNewTool(
		"read_document",
		"Read the full official text of a specific policy document or FAQ by doc_id or slug within the active workspace scope.",
		func(ctx context.Context, in readDocumentArgs) (map[string]any, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok || tc.WorkspaceID == uuid.Nil {
				return nil, errors.New("missing workspace turn context")
			}
			if svc.queries == nil {
				return nil, errors.New("knowledge store unavailable")
			}

			wsUUID := pgtype.UUID{Bytes: tc.WorkspaceID, Valid: true}
			var (
				doc sqlc.KnowledgeDoc
				err error
			)
			rawID := strings.TrimSpace(in.DocID)
			rawSlug := strings.TrimSpace(in.Slug)
			switch {
			case rawID != "":
				parsedID, pErr := uuid.Parse(rawID)
				if pErr != nil {
					return map[string]any{"found": false, "error": "invalid doc_id format"}, nil
				}
				doc, err = svc.queries.GetKnowledgeDocByID(ctx, sqlc.GetKnowledgeDocByIDParams{
					ID:          pgtype.UUID{Bytes: parsedID, Valid: true},
					WorkspaceID: wsUUID,
				})
			case rawSlug != "":
				doc, err = svc.queries.GetKnowledgeDocBySlug(ctx, sqlc.GetKnowledgeDocBySlugParams{
					WorkspaceID: wsUUID,
					Slug:        rawSlug,
				})
			default:
				return map[string]any{"found": false, "error": "doc_id or slug is required"}, nil
			}
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return map[string]any{"found": false, "error": "document not found"}, nil
				}
				return nil, fmt.Errorf("read knowledge document: %w", err)
			}

			if len(tc.KBCategories) > 0 && !categoryAllowed(doc.Category, tc.KBCategories) {
				return map[string]any{
					"found": false,
					"error": "document category is outside your assigned knowledge scope",
				}, nil
			}
			if doc.ExpiresAt.Valid && doc.ExpiresAt.Time.Before(time.Now()) {
				return map[string]any{
					"found": false,
					"error": "document has expired",
				}, nil
			}

			content, truncated := truncateRunes(doc.Content, maxReadDocumentRunes)
			return map[string]any{
				"found":            true,
				"doc_id":           uuid.UUID(doc.ID.Bytes).String(),
				"title":            doc.Title,
				"slug":             doc.Slug,
				"category":         doc.Category,
				"doc_kind":         doc.DocKind,
				"applicable_scope": doc.ApplicableScope,
				"linked_tools":     parseJSONStringSlice(doc.LinkedTools),
				"version_no":       doc.VersionNo,
				"content":          content,
				"truncated":        truncated,
			}, nil
		},
	))
}

func resolveToolCategories(profileScope []string, requested string) ([]string, error) {
	req := strings.TrimSpace(requested)
	if len(profileScope) == 0 {
		if req == "" {
			return nil, nil
		}
		return []string{req}, nil
	}
	if req == "" {
		out := make([]string, 0, len(profileScope))
		for _, c := range profileScope {
			if trimmed := strings.TrimSpace(c); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, nil
	}
	if !categoryAllowed(req, profileScope) {
		return nil, errors.New("requested category is outside profile knowledge scope")
	}
	return []string{req}, nil
}

func categoryAllowed(category string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	target := strings.ToLower(strings.TrimSpace(category))
	if target == "" {
		return false
	}
	for _, a := range allowed {
		if strings.ToLower(strings.TrimSpace(a)) == target {
			return true
		}
	}
	return false
}

func truncateRunes(s string, maxRunes int) (string, bool) {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s, false
	}
	return string(runes[:maxRunes]) + "\n...(truncated)", true
}
