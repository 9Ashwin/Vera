package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// --- Visitor Long-Term Memories ---

func (h *WorkspaceSuiteHandler) ListConversationMemories(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	includeHistory := r.URL.Query().Get("include_history") == "true" || r.URL.Query().Get("include_history") == "1"
	bundle, err := h.memorySvc.ListBundle(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), includeHistory)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (h *WorkspaceSuiteHandler) AddConversationMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Category  string `json:"category"`
		Content   string `json:"content"`
		MemoryKey string `json:"memory_key"`
		Tier      string `json:"tier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	item, err := h.memorySvc.AddGoverned(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), memory.AddMemoryInput{
		Category:  req.Category,
		Content:   req.Content,
		Source:    "operator",
		MemoryKey: req.MemoryKey,
		Tier:      req.Tier,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *WorkspaceSuiteHandler) UpdateVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	var req memory.UpdateMemoryInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	item, err := h.memorySvc.Update(r.Context(), p.WorkspaceID, memID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *WorkspaceSuiteHandler) ApproveVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	item, err := h.memorySvc.Approve(r.Context(), p.WorkspaceID, memID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *WorkspaceSuiteHandler) RejectVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	if err := h.memorySvc.Reject(r.Context(), p.WorkspaceID, memID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (h *WorkspaceSuiteHandler) DeleteVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	if err := h.memorySvc.Delete(r.Context(), p.WorkspaceID, memID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *WorkspaceSuiteHandler) UpdateVisitorMemoryState(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	st, err := h.memorySvc.SetVisitorEnabled(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), req.Enabled)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"visitor_id": uuid.UUID(conv.VisitorID.Bytes).String(),
		"enabled":    st.Enabled,
		"generation": st.Generation,
	})
}

func (h *WorkspaceSuiteHandler) ClearConversationMemories(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	gen, err := h.memorySvc.ClearVisitorMemories(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), string(p.Kind), p.SubjectID.String())
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "cleared",
		"generation": gen,
	})
}
