package knowledge

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SearchHit represents a ranked policy chunk returned by Retriever.
type SearchHit struct {
	ChunkID    uuid.UUID `json:"chunk_id"`
	DocID      uuid.UUID `json:"doc_id"`
	ChunkIndex int       `json:"chunk_index,omitempty"`
	Title      string    `json:"title"`
	Slug       string    `json:"slug"`
	Category   string    `json:"category,omitempty"`
	DocKind    string    `json:"doc_kind,omitempty"` // document | faq
	Content    string    `json:"content"`
	Score      float64   `json:"score"`
	MatchType  string    `json:"match_type,omitempty"` // hybrid | keyword | semantic | reranked
}

// Retriever is the pluggable knowledge search interface (Hybrid BM25 + pgvector RRF + optional Cross-Encoder Rerank).
type Retriever interface {
	Search(ctx context.Context, workspaceID uuid.UUID, query string, topK int) ([]SearchHit, error)
	SearchScoped(ctx context.Context, workspaceID uuid.UUID, query string, topK int, categories []string) ([]SearchHit, error)
}

// Service manages workspace policy documents, structured FAQs, chunking, revisions, lifecycle, and two-stage hybrid retrieval.
type Service struct {
	pool          *pgxpool.Pool
	queries       *sqlc.Queries
	authSvc       *auth.Service
	embedder      *Embedder
	reranker      *Reranker
	urlHTTPClient *http.Client
}

// SetURLHTTPClient overrides the HTTP client used by ImportFromURL (intended for tests).
func (s *Service) SetURLHTTPClient(c *http.Client) {
	if s != nil {
		s.urlHTTPClient = c
	}
}

func NewService(pool *pgxpool.Pool, queries *sqlc.Queries, authSvc *auth.Service, embedders ...*Embedder) *Service {
	var emb *Embedder
	if len(embedders) > 0 && embedders[0] != nil {
		emb = embedders[0]
	} else {
		emb = NewEmbedder("", "", "")
	}
	return &Service{pool: pool, queries: queries, authSvc: authSvc, embedder: emb}
}

// SetReranker attaches an optional cross-encoder reranker for second-stage precision scoring.
func (s *Service) SetReranker(r *Reranker) {
	if s != nil {
		s.reranker = r
	}
}

// ReindexResult summarizes a workspace-wide vector re-embedding pass.
type ReindexResult struct {
	DocsReindexed   int    `json:"docs_reindexed"`
	ChunksReindexed int    `json:"chunks_reindexed"`
	EmbedModel      string `json:"embed_model"`
}

// ReindexWorkspace re-chunks and re-embeds every knowledge document in the actor's workspace
// using the currently configured embedding provider (e.g., SiliconFlow BAAI/bge-m3).
func (s *Service) ReindexWorkspace(ctx context.Context, actor auth.Principal) (ReindexResult, error) {
	wsUUID := pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true}
	docs, err := s.queries.ListKnowledgeDocsByWorkspace(ctx, wsUUID)
	if err != nil {
		return ReindexResult{}, apperror.Internal("list knowledge docs for reindex", err)
	}
	res := ReindexResult{EmbedModel: s.embedder.Model()}
	for _, doc := range docs {
		if err := s.queries.DeleteChunksByDocID(ctx, doc.ID); err != nil {
			return res, apperror.Internal("clear chunks during reindex", err)
		}
		var similarQuestions []string
		_ = json.Unmarshal(doc.SimilarQuestions, &similarQuestions)
		chunks := buildIndexChunks(doc.Title, doc.Content, doc.DocKind, similarQuestions)
		for i, chunk := range chunks {
			vec := s.embedder.Embed(ctx, doc.Title+"\n"+chunk)
			if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
				WorkspaceID: wsUUID,
				DocID:       doc.ID,
				ChunkIndex:  int32(i),
				Title:       doc.Title,
				Content:     chunk,
				Embedding:   vec,
			}); err != nil {
				return res, apperror.Internal("insert chunk during reindex", err)
			}
			res.ChunksReindexed++
		}
		res.DocsReindexed++
	}
	if res.DocsReindexed > 0 {
		s.bumpKBGeneration(ctx, actor.WorkspaceID)
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.reindex", "workspace", actor.WorkspaceID.String(), map[string]any{
			"docs_reindexed":   res.DocsReindexed,
			"chunks_reindexed": res.ChunksReindexed,
			"embed_model":      res.EmbedModel,
		})
	}
	return res, nil
}

// UpsertDocumentInput carries structured metadata for creating/updating either a Policy Document or a Structured FAQ.
type UpsertDocumentInput struct {
	Title            string
	Slug             string
	Content          string
	Category         string
	FileType         string
	DocKind          string     // document | faq
	SimilarQuestions []string   // optional alternative phrasings for FAQ recall
	ExpiresAt        *time.Time // optional expiration timestamp
}

// UpsertDocument creates or updates a knowledge document with default metadata.
func (s *Service) UpsertDocument(ctx context.Context, actor auth.Principal, title, slug, content string) (sqlc.KnowledgeDoc, error) {
	return s.UpsertDocumentWithMeta(ctx, actor, title, slug, content, "通用政策", "markdown")
}

// UpsertDocumentWithMeta creates or updates a knowledge document, stores a revision, re-chunks & embeds it, and audits.
func (s *Service) UpsertDocumentWithMeta(ctx context.Context, actor auth.Principal, title, slug, content, category, fileType string) (sqlc.KnowledgeDoc, error) {
	return s.UpsertDocumentFull(ctx, actor, UpsertDocumentInput{
		Title:    title,
		Slug:     slug,
		Content:  content,
		Category: category,
		FileType: fileType,
		DocKind:  "document",
	})
}

// UpsertDocumentFull creates or updates a Policy Document or Structured FAQ with optional expiry & similar questions.
func (s *Service) UpsertDocumentFull(ctx context.Context, actor auth.Principal, in UpsertDocumentInput) (sqlc.KnowledgeDoc, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_input", "title and content are required")
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		prefix := "doc-"
		if strings.EqualFold(strings.TrimSpace(in.DocKind), "faq") {
			prefix = "faq-"
		}
		slug = prefix + uuid.NewString()[:8]
	}
	category := cmp.Or(strings.TrimSpace(in.Category), "通用政策")
	fileType := cmp.Or(strings.TrimSpace(in.FileType), "markdown")
	docKind := "document"
	if strings.EqualFold(strings.TrimSpace(in.DocKind), "faq") {
		docKind = "faq"
	}
	cleanedSimilar := make([]string, 0, len(in.SimilarQuestions))
	for _, sq := range in.SimilarQuestions {
		if trimmed := strings.TrimSpace(sq); trimmed != "" {
			cleanedSimilar = append(cleanedSimilar, trimmed)
		}
	}

	doc, err := s.upsertDocFullInternal(ctx, actor.WorkspaceID, title, slug, content, "manual", category, fileType, docKind, cleanedSimilar, in.ExpiresAt, actor.SubjectID.String())
	if err != nil {
		return sqlc.KnowledgeDoc{}, err
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.upsert", "knowledge_doc", uuid.UUID(doc.ID.Bytes).String(), map[string]any{
			"title":     doc.Title,
			"slug":      doc.Slug,
			"category":  doc.Category,
			"file_type": doc.FileType,
			"doc_kind":  doc.DocKind,
		})
	}
	return doc, nil
}

func (s *Service) upsertDocInternal(ctx context.Context, workspaceID uuid.UUID, title, slug, content, source, category, fileType, savedBy string) (sqlc.KnowledgeDoc, error) {
	return s.upsertDocFullInternal(ctx, workspaceID, title, slug, content, source, category, fileType, "document", nil, nil, savedBy)
}

func (s *Service) upsertDocFullInternal(
	ctx context.Context,
	workspaceID uuid.UUID,
	title, slug, content, source, category, fileType, docKind string,
	similarQuestions []string,
	expiresAt *time.Time,
	savedBy string,
) (sqlc.KnowledgeDoc, error) {
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	if similarQuestions == nil {
		similarQuestions = []string{}
	}
	similarJSON, _ := json.Marshal(similarQuestions)
	var expTS pgtype.Timestamptz
	if expiresAt != nil && !expiresAt.IsZero() {
		expTS = pgtype.Timestamptz{Time: expiresAt.UTC(), Valid: true}
	}

	doc, err := s.queries.UpsertKnowledgeDoc(ctx, sqlc.UpsertKnowledgeDocParams{
		WorkspaceID:      wsUUID,
		Title:            title,
		Slug:             slug,
		Content:          content,
		Source:           source,
		Category:         cmp.Or(category, "通用政策"),
		FileType:         cmp.Or(fileType, "markdown"),
		DocKind:          cmp.Or(docKind, "document"),
		SimilarQuestions: similarJSON,
		ExpiresAt:        expTS,
	})
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("upsert knowledge doc", err)
	}

	if source != "seed" {
		_, _ = s.queries.InsertKnowledgeDocRevision(ctx, sqlc.InsertKnowledgeDocRevisionParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			Title:       doc.Title,
			Category:    doc.Category,
			Content:     doc.Content,
			SavedBy:     savedBy,
		})
	}

	if err := s.queries.DeleteChunksByDocID(ctx, doc.ID); err != nil {
		return sqlc.KnowledgeDoc{}, apperror.Internal("clear old chunks", err)
	}

	chunks := buildIndexChunks(title, content, docKind, similarQuestions)
	for i, chunk := range chunks {
		vec := s.embedder.Embed(ctx, title+"\n"+chunk)
		if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			ChunkIndex:  int32(i),
			Title:       title,
			Content:     chunk,
			Embedding:   vec,
		}); err != nil {
			return sqlc.KnowledgeDoc{}, apperror.Internal("insert knowledge chunk", err)
		}
	}
	if source != "seed" {
		s.bumpKBGeneration(ctx, workspaceID)
	}
	return doc, nil
}

// ListDocuments lists all knowledge documents in workspaceID.
func (s *Service) ListDocuments(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.KnowledgeDoc, error) {
	rows, err := s.queries.ListKnowledgeDocsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list knowledge docs", err)
	}
	return rows, nil
}

// ListChunks returns the retrieval chunks for a single document.
func (s *Service) ListChunks(ctx context.Context, workspaceID, docID uuid.UUID) ([]sqlc.ListChunksByDocIDRow, error) {
	rows, err := s.queries.ListChunksByDocID(ctx, sqlc.ListChunksByDocIDParams{
		DocID:       pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list knowledge chunks", err)
	}
	return rows, nil
}

// UpdateChunk updates a single chunk's text and refreshes its semantic embedding.
func (s *Service) UpdateChunk(ctx context.Context, actor auth.Principal, chunkID uuid.UUID, content string) (sqlc.UpdateKnowledgeChunkContentRow, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return sqlc.UpdateKnowledgeChunkContentRow{}, apperror.BadRequest("invalid_input", "chunk content is required")
	}
	vec := s.embedder.Embed(ctx, content)
	row, err := s.queries.UpdateKnowledgeChunkContent(ctx, sqlc.UpdateKnowledgeChunkContentParams{
		ID:          pgtype.UUID{Bytes: chunkID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		Content:     content,
		Embedding:   vec,
	})
	if err != nil {
		return sqlc.UpdateKnowledgeChunkContentRow{}, apperror.NotFound("chunk_not_found", "knowledge chunk not found")
	}
	s.bumpKBGeneration(ctx, actor.WorkspaceID)
	return row, nil
}

// ListRevisions returns saved revision history for a document.
func (s *Service) ListRevisions(ctx context.Context, workspaceID, docID uuid.UUID) ([]sqlc.KnowledgeDocRevision, error) {
	rows, err := s.queries.ListKnowledgeDocRevisions(ctx, sqlc.ListKnowledgeDocRevisionsParams{
		DocID:       pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list knowledge revisions", err)
	}
	return rows, nil
}

// RollbackRevision restores a document to a previous revision snapshot.
func (s *Service) RollbackRevision(ctx context.Context, actor auth.Principal, docID, revisionID uuid.UUID) (sqlc.KnowledgeDoc, error) {
	doc, err := s.queries.GetKnowledgeDocByID(ctx, sqlc.GetKnowledgeDocByIDParams{
		ID:          pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return sqlc.KnowledgeDoc{}, apperror.NotFound("doc_not_found", "knowledge document not found")
	}
	rev, err := s.queries.GetKnowledgeDocRevision(ctx, sqlc.GetKnowledgeDocRevisionParams{
		ID:          pgtype.UUID{Bytes: revisionID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil || rev.DocID != doc.ID {
		return sqlc.KnowledgeDoc{}, apperror.NotFound("revision_not_found", "revision not found")
	}
	return s.UpsertDocumentWithMeta(ctx, actor, rev.Title, doc.Slug, rev.Content, rev.Category, doc.FileType)
}

// DeleteDocument removes a knowledge document (cascading to chunks) and audits the action.
func (s *Service) DeleteDocument(ctx context.Context, actor auth.Principal, docID uuid.UUID) error {
	n, err := s.queries.DeleteKnowledgeDoc(ctx, sqlc.DeleteKnowledgeDocParams{
		ID:          pgtype.UUID{Bytes: docID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("delete knowledge doc", err)
	}
	if n == 0 {
		return apperror.NotFound("doc_not_found", "knowledge document not found")
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.delete", "knowledge_doc", docID.String(), nil)
	}
	s.bumpKBGeneration(ctx, actor.WorkspaceID)
	return nil
}

func (s *Service) bumpKBGeneration(ctx context.Context, workspaceID uuid.UUID) {
	if s == nil || s.queries == nil || workspaceID == uuid.Nil {
		return
	}
	if _, err := s.queries.BumpWorkspaceKBGeneration(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true}); err != nil {
		slog.WarnContext(ctx, "bump workspace kb generation failed", "workspace_id", workspaceID, "error", err)
	}
}
