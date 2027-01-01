package handlers

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const chunkPreviewMaxContentRunes = 200000

// KnowledgeHandler serves knowledge document CRUD, multi-format uploads, chunks, revisions, and hybrid search.
type KnowledgeHandler struct {
	svc *knowledge.Service
}

func NewKnowledgeHandler(svc *knowledge.Service) *KnowledgeHandler {
	return &KnowledgeHandler{svc: svc}
}

func (h *KnowledgeHandler) ListDocs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	docs, err := h.svc.ListDocuments(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

func (h *KnowledgeHandler) UpsertDoc(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Title            string   `json:"title"`
		Slug             string   `json:"slug"`
		Category         string   `json:"category"`
		FileType         string   `json:"file_type"`
		Content          string   `json:"content"`
		DocKind          string   `json:"doc_kind"`
		SimilarQuestions []string `json:"similar_questions"`
		ExpiresAt        string   `json:"expires_at"`
		EntityAliases    []string `json:"entity_aliases"`
		ApplicableScope  string   `json:"applicable_scope"`
		LinkedTools      []string `json:"linked_tools"`
		OwnerName        string   `json:"owner_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	var expiresAt *time.Time
	if rawExp := strings.TrimSpace(req.ExpiresAt); rawExp != "" {
		if t, err := time.Parse(time.RFC3339, rawExp); err == nil {
			expiresAt = &t
		} else if t, err := time.Parse("2006-01-02", rawExp); err == nil {
			endOfDay := t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
			expiresAt = &endOfDay
		} else {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_expires_at", "expires_at must be RFC3339 or YYYY-MM-DD"))
			return
		}
	}
	doc, err := h.svc.UpsertDocumentFull(r.Context(), p, knowledge.UpsertDocumentInput{
		Title:            req.Title,
		Slug:             req.Slug,
		Content:          req.Content,
		Category:         req.Category,
		FileType:         req.FileType,
		DocKind:          req.DocKind,
		SimilarQuestions: req.SimilarQuestions,
		ExpiresAt:        expiresAt,
		EntityAliases:    req.EntityAliases,
		ApplicableScope:  req.ApplicableScope,
		LinkedTools:      req.LinkedTools,
		OwnerName:        req.OwnerName,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

// UploadDoc parses .md/.txt/.pdf/.docx/.xlsx/.csv files and saves them directly to the knowledge base.
func (h *KnowledgeHandler) UploadDoc(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_multipart", "请通过表单上传文档文件（最大 16MB）"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_file", "请选择要导入的文件"))
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("read uploaded file", err))
		return
	}
	parsed, err := knowledge.ParseUploadedFile(header.Filename, raw)
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("parse_failed", err.Error()))
		return
	}

	title := cmp.Or(strings.TrimSpace(r.FormValue("title")), parsed.Title)
	category := cmp.Or(strings.TrimSpace(r.FormValue("category")), "通用政策")
	slug := strings.TrimSpace(r.FormValue("slug"))

	doc, err := h.svc.UpsertDocumentWithMeta(r.Context(), p, title, slug, parsed.Content, category, parsed.FileType)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

// ImportURL fetches a public help-center or policy web page (with SSRF validation) and ingests it into the KB.
func (h *KnowledgeHandler) ImportURL(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req knowledge.ImportURLInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	doc, err := h.svc.ImportFromURL(r.Context(), p, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (h *KnowledgeHandler) ListChunks(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid document id"))
		return
	}
	chunks, err := h.svc.ListChunks(r.Context(), p.WorkspaceID, docID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chunks": chunks})
}

func (h *KnowledgeHandler) UpdateChunk(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chunkID, err := uuid.Parse(chi.URLParam(r, "chunkId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid chunk id"))
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	row, err := h.svc.UpdateChunk(r.Context(), p, chunkID, req.Content)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *KnowledgeHandler) ListRevisions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid document id"))
		return
	}
	revs, err := h.svc.ListRevisions(r.Context(), p.WorkspaceID, docID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (h *KnowledgeHandler) RollbackRevision(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid document id"))
		return
	}
	revID, err := uuid.Parse(chi.URLParam(r, "revId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid revision id"))
		return
	}
	doc, err := h.svc.RollbackRevision(r.Context(), p, docID, revID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (h *KnowledgeHandler) DeleteDoc(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid document id"))
		return
	}
	if err := h.svc.DeleteDocument(r.Context(), p, docID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *KnowledgeHandler) SearchDocs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	q := r.URL.Query().Get("q")
	hits, err := h.svc.Search(r.Context(), p.WorkspaceID, q, 5)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"query": q, "hits": hits})
}

func (h *KnowledgeHandler) ListSkills(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"skills": knowledge.ListEmbeddedSkills()})
}

func (h *KnowledgeHandler) ReindexDocs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	res, err := h.svc.ReindexWorkspace(r.Context(), p)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// PreviewChunks previews how a knowledge document body would be chunked for indexing.
func (h *KnowledgeHandler) PreviewChunks(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		DocKind string `json:"doc_kind"`
		Mode    string `json:"mode"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("content_required", "content is required"))
		return
	}
	if utf8.RuneCountInString(req.Content) > chunkPreviewMaxContentRunes {
		apperror.WriteHTTP(w, apperror.BadRequest("content_too_large", "content must be at most 200000 characters"))
		return
	}
	mode := knowledge.NormalizeChunkMode(req.Mode)
	chunks := knowledge.PreviewChunks(req.Title, req.Content, req.DocKind, mode)
	totalRunes := 0
	for _, chunk := range chunks {
		totalRunes += chunk.RuneCount
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chunks":       chunks,
		"mode":         mode,
		"total_chunks": len(chunks),
		"total_runes":  totalRunes,
	})
}

// GetRetrievalStatus reports the active embedding and rerank providers plus fallback state.
// Route: GET /api/v1/desk/knowledge/retrieval-status
func (h *KnowledgeHandler) GetRetrievalStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.RetrievalStatus())
}

// SearchLab runs keyword, vector, and hybrid retrieval independently and returns hits with latency.
func (h *KnowledgeHandler) SearchLab(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Query    string `json:"query"`
		TopK     int    `json:"top_k"`
		Category string `json:"category"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("query_required", "query is required"))
		return
	}
	res, err := h.svc.SearchLab(r.Context(), p.WorkspaceID, req.Query, req.TopK, req.Category)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
