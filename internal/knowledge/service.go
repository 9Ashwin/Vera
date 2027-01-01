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
	ChunkID         uuid.UUID `json:"chunk_id"`
	DocID           uuid.UUID `json:"doc_id"`
	ChunkIndex      int       `json:"chunk_index,omitempty"`
	Title           string    `json:"title"`
	Slug            string    `json:"slug"`
	Category        string    `json:"category,omitempty"`
	DocKind         string    `json:"doc_kind,omitempty"` // rule | document | faq
	ApplicableScope string    `json:"applicable_scope,omitempty"`
	LinkedTools     []string  `json:"linked_tools,omitempty"`
	VersionNo       int       `json:"version_no,omitempty"`
	Content         string    `json:"content"`
	Score           float64   `json:"score"`
	MatchType       string    `json:"match_type,omitempty"` // hybrid | keyword | semantic | reranked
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

// RetrievalStatus describes the configured embedding/rerank providers behind knowledge retrieval.
// It only reports static configuration (no remote probes) so callers can surface degraded modes.
type RetrievalStatus struct {
	EmbeddingMode  string `json:"embedding_mode"`  // remote | local_fallback
	EmbeddingModel string `json:"embedding_model"` // remote model name or local-semantic-fallback
	RerankEnabled  bool   `json:"rerank_enabled"`
	RerankModel    string `json:"rerank_model"`
	VectorEnabled  bool   `json:"vector_enabled"`
	VectorDegraded bool   `json:"vector_degraded"`
}

// RetrievalStatus reports the active embedding and rerank providers, including fallback state.
func (s *Service) RetrievalStatus() RetrievalStatus {
	status := RetrievalStatus{
		EmbeddingMode:  EmbeddingModeLocalFallback,
		EmbeddingModel: LocalFallbackEmbeddingModel,
		VectorEnabled:  true,
		VectorDegraded: true,
	}
	if s == nil {
		return status
	}
	if s.embedder != nil {
		status.EmbeddingMode = s.embedder.Mode()
		status.EmbeddingModel = s.embedder.Model()
	}
	status.VectorDegraded = status.EmbeddingMode != EmbeddingModeRemote
	if s.reranker != nil && s.reranker.Enabled() {
		status.RerankEnabled = true
		status.RerankModel = s.reranker.Model()
	}
	return status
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
		chunks := buildIndexChunks(
			doc.Title,
			doc.Content,
			doc.DocKind,
			similarQuestions,
			parseJSONStringSlice(doc.EntityAliases),
			doc.ApplicableScope,
		)
		inputs := make([]string, len(chunks))
		for i, chunk := range chunks {
			inputs[i] = doc.Title + "\n" + chunk
		}
		vecs := s.embedder.EmbedBatch(ctx, inputs)
		for i, chunk := range chunks {
			if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
				WorkspaceID: wsUUID,
				DocID:       doc.ID,
				ChunkIndex:  int32(i),
				Title:       doc.Title,
				Content:     chunk,
				Embedding:   vecs[i],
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

// UpsertDocumentInput carries structured metadata for creating/updating a Mandatory Rule, Policy Document, or Structured FAQ.
type UpsertDocumentInput struct {
	Title            string
	Slug             string
	Content          string
	Category         string
	FileType         string
	DocKind          string     // rule | document | faq
	SimilarQuestions []string   // optional alternative phrasings for FAQ/rule recall
	ExpiresAt        *time.Time // optional expiration timestamp
	EntityAliases    []string   // Meituan AIDE: aliases/synonyms for retrieval normalization
	ApplicableScope  string     // Meituan AIDE: explicit applicability boundary
	LinkedTools      []string   // Meituan AIDE: bound verification/action tools
	OwnerName        string     // Meituan CARE: documented owner
}

// UpsertDocumentWithMeta creates or updates a knowledge document, stores a revision, re-chunks & embeds it, and audits.
func (s *Service) UpsertDocumentWithMeta(ctx context.Context, actor auth.Principal, title, slug, content, category, fileType string) (sqlc.KnowledgeDoc, error) {
	in := UpsertDocumentInput{
		Title:    title,
		Slug:     slug,
		Content:  content,
		Category: category,
		FileType: fileType,
		DocKind:  DocKindDocument,
	}
	if s.queries != nil && strings.TrimSpace(slug) != "" {
		if existing, err := s.queries.GetKnowledgeDocBySlug(ctx, sqlc.GetKnowledgeDocBySlugParams{
			WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
			Slug:        strings.TrimSpace(slug),
		}); err == nil {
			in.DocKind = existing.DocKind
			in.SimilarQuestions = parseJSONStringSlice(existing.SimilarQuestions)
			in.EntityAliases = parseJSONStringSlice(existing.EntityAliases)
			in.ApplicableScope = existing.ApplicableScope
			in.LinkedTools = parseJSONStringSlice(existing.LinkedTools)
			in.OwnerName = existing.OwnerName
			if existing.ExpiresAt.Valid {
				t := existing.ExpiresAt.Time
				in.ExpiresAt = &t
			}
		}
	}
	return s.UpsertDocumentFull(ctx, actor, in)
}

// UpsertDocumentFull creates or updates a Mandatory Rule, Policy Document, or Structured FAQ with governance metadata.
func (s *Service) UpsertDocumentFull(ctx context.Context, actor auth.Principal, in UpsertDocumentInput) (sqlc.KnowledgeDoc, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return sqlc.KnowledgeDoc{}, apperror.BadRequest("invalid_input", "title and content are required")
	}
	docKind := normalizeDocKind(in.DocKind)
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		prefix := "doc-"
		switch docKind {
		case DocKindRule:
			prefix = "rule-"
		case DocKindFAQ:
			prefix = "faq-"
		}
		slug = prefix + uuid.NewString()[:8]
	}
	in.Title = title
	in.Slug = slug
	in.Content = content
	in.Category = cmp.Or(strings.TrimSpace(in.Category), "通用政策")
	in.FileType = cmp.Or(strings.TrimSpace(in.FileType), "markdown")
	in.DocKind = docKind
	in.SimilarQuestions = cleanStringSlice(in.SimilarQuestions)
	in.EntityAliases = cleanStringSlice(in.EntityAliases)
	in.ApplicableScope = strings.TrimSpace(in.ApplicableScope)
	in.LinkedTools = cleanStringSlice(in.LinkedTools)
	in.OwnerName = strings.TrimSpace(in.OwnerName)

	doc, err := s.upsertDocFullInternal(ctx, actor.WorkspaceID, "manual", actor.SubjectID.String(), in)
	if err != nil {
		return sqlc.KnowledgeDoc{}, err
	}
	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "knowledge.upsert", "knowledge_doc", uuid.UUID(doc.ID.Bytes).String(), map[string]any{
			"title":      doc.Title,
			"slug":       doc.Slug,
			"category":   doc.Category,
			"file_type":  doc.FileType,
			"doc_kind":   doc.DocKind,
			"version_no": doc.VersionNo,
			"owner_name": doc.OwnerName,
		})
	}
	return doc, nil
}

func (s *Service) upsertDocInternal(ctx context.Context, workspaceID uuid.UUID, source, savedBy string, in UpsertDocumentInput) (sqlc.KnowledgeDoc, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Slug = strings.TrimSpace(in.Slug)
	in.Content = strings.TrimSpace(in.Content)
	in.Category = cmp.Or(strings.TrimSpace(in.Category), "通用政策")
	in.FileType = cmp.Or(strings.TrimSpace(in.FileType), "markdown")
	in.DocKind = normalizeDocKind(in.DocKind)
	in.SimilarQuestions = cleanStringSlice(in.SimilarQuestions)
	in.EntityAliases = cleanStringSlice(in.EntityAliases)
	in.ApplicableScope = strings.TrimSpace(in.ApplicableScope)
	in.LinkedTools = cleanStringSlice(in.LinkedTools)
	in.OwnerName = strings.TrimSpace(in.OwnerName)
	return s.upsertDocFullInternal(ctx, workspaceID, source, savedBy, in)
}

func (s *Service) upsertDocFullInternal(
	ctx context.Context,
	workspaceID uuid.UUID,
	source, savedBy string,
	in UpsertDocumentInput,
) (sqlc.KnowledgeDoc, error) {
	wsUUID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	var expTS pgtype.Timestamptz
	if in.ExpiresAt != nil && !in.ExpiresAt.IsZero() {
		expTS = pgtype.Timestamptz{Time: in.ExpiresAt.UTC(), Valid: true}
	}

	doc, err := s.queries.UpsertKnowledgeDoc(ctx, sqlc.UpsertKnowledgeDocParams{
		WorkspaceID:      wsUUID,
		Title:            in.Title,
		Slug:             in.Slug,
		Content:          in.Content,
		Source:           source,
		Category:         cmp.Or(in.Category, "通用政策"),
		FileType:         cmp.Or(in.FileType, "markdown"),
		DocKind:          normalizeDocKind(in.DocKind),
		SimilarQuestions: marshalJSONStringSlice(in.SimilarQuestions),
		ExpiresAt:        expTS,
		EntityAliases:    marshalJSONStringSlice(in.EntityAliases),
		ApplicableScope:  in.ApplicableScope,
		LinkedTools:      marshalJSONStringSlice(in.LinkedTools),
		OwnerName:        in.OwnerName,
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

	chunks := buildIndexChunks(doc.Title, doc.Content, doc.DocKind, in.SimilarQuestions, in.EntityAliases, in.ApplicableScope)
	inputs := make([]string, len(chunks))
	for i, chunk := range chunks {
		inputs[i] = doc.Title + "\n" + chunk
	}
	vecs := s.embedder.EmbedBatch(ctx, inputs)
	for i, chunk := range chunks {
		if _, err := s.queries.InsertKnowledgeChunk(ctx, sqlc.InsertKnowledgeChunkParams{
			WorkspaceID: wsUUID,
			DocID:       doc.ID,
			ChunkIndex:  int32(i),
			Title:       doc.Title,
			Content:     chunk,
			Embedding:   vecs[i],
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
