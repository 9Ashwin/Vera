package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// ApprovalHandler exposes Visitor Confirmation, Operator Approval, and Tool Execution Trace endpoints.
type ApprovalHandler struct {
	approvals *ledger.ApprovalService
	ledgerSvc *ledger.Service
	convSvc   *conversation.Service
}

func NewApprovalHandler(approvals *ledger.ApprovalService, ledgerSvc *ledger.Service, convSvc *conversation.Service) *ApprovalHandler {
	return &ApprovalHandler{approvals: approvals, ledgerSvc: ledgerSvc, convSvc: convSvc}
}

func (h *ApprovalHandler) ListVisitorApprovals(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	rows, err := h.approvals.ListByConversation(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": rows})
}

func (h *ApprovalHandler) DecideVisitorConfirmation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	appID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid approval id"))
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	out, err := h.approvals.DecideVisitorConfirmation(r.Context(), p, appID, req.Approve, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ApprovalHandler) ListDeskApprovals(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	rows, err := h.approvals.ListByWorkspace(r.Context(), p.WorkspaceID, status, 50)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": rows})
}

func (h *ApprovalHandler) DecideOperatorApproval(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	appID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid approval id"))
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	out, err := h.approvals.DecideOperatorApproval(r.Context(), p, appID, req.Approve, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ApprovalHandler) RetryOperatorApprovalExecution(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	appID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid approval id"))
		return
	}
	out, err := h.approvals.RetryExecution(r.Context(), p, appID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ApprovalHandler) ListDeskToolExecutions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	rows, err := h.ledgerSvc.ListByConversation(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool_executions": rows})
}
