package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// EvalStudioHandler exposes Datasets, Cases, Feedback Promotion, Experiment Runs, and A/B Version Compare.
type EvalStudioHandler struct {
	svc     *evalstudio.Service
	authSvc *auth.Service
	tp      *telemetry.Provider
}

func NewEvalStudioHandler(svc *evalstudio.Service, authSvc *auth.Service, tp *telemetry.Provider) *EvalStudioHandler {
	return &EvalStudioHandler{
		svc:     svc,
		authSvc: authSvc,
		tp:      tp,
	}
}

func (h *EvalStudioHandler) ListDatasets(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.svc.ListDatasets(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list eval datasets", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"datasets":    rows,
		"otlp_target": h.tp.ExportTarget(),
	})
}

func (h *EvalStudioHandler) CreateDataset(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req evalstudio.CreateDatasetInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	ds, err := h.svc.CreateDataset(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ds)
}

func (h *EvalStudioHandler) ListCases(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	dsID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid dataset id"))
		return
	}
	rows, err := h.svc.ListCases(r.Context(), p.WorkspaceID, dsID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list eval cases", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cases": rows})
}

func (h *EvalStudioHandler) CreateCase(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	dsID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid dataset id"))
		return
	}
	var req evalstudio.CreateCaseInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	created, err := h.svc.UpsertCase(r.Context(), p.WorkspaceID, dsID, req, nil)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *EvalStudioHandler) DeleteCase(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	caseID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid case id"))
		return
	}
	if err := h.svc.DeleteCase(r.Context(), p.WorkspaceID, caseID); err != nil {
		apperror.WriteHTTP(w, apperror.Internal("delete eval case", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *EvalStudioHandler) PromoteFeedback(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fbID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid feedback id"))
		return
	}
	var req struct {
		DatasetID string `json:"dataset_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var dsPtr *uuid.UUID
	if req.DatasetID != "" {
		if parsed, pErr := uuid.Parse(req.DatasetID); pErr == nil {
			dsPtr = &parsed
		}
	}
	created, err := h.svc.PromoteFeedbackToCase(r.Context(), p.WorkspaceID, fbID, dsPtr)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "eval.promote_feedback", "eval_case", uuid.UUID(created.ID.Bytes).String(), map[string]any{
			"feedback_id": fbID.String(),
		})
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *EvalStudioHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var dsPtr *uuid.UUID
	if raw := r.URL.Query().Get("dataset_id"); raw != "" {
		if parsed, err := uuid.Parse(raw); err == nil {
			dsPtr = &parsed
		}
	}
	rows, err := h.svc.ListRuns(r.Context(), p.WorkspaceID, dsPtr)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list eval runs", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": rows})
}

func (h *EvalStudioHandler) RunExperiment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		DatasetID      string `json:"dataset_id"`
		CandidateName  string `json:"candidate_name"`
		ModelSlot      string `json:"model_slot"`
		PromptOverride string `json:"prompt_override"`
		JudgeEnabled   *bool  `json:"judge_enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	dsID, err := uuid.Parse(req.DatasetID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_dataset_id", "valid dataset_id is required"))
		return
	}
	if h.authSvc != nil && h.authSvc.IsSandboxWorkspace(r.Context(), p.WorkspaceID) {
		if cases, cErr := h.svc.ListCases(r.Context(), p.WorkspaceID, dsID); cErr == nil && len(cases) > 10 {
			apperror.WriteHTTP(w, apperror.Forbidden("sandbox_eval_limit", "bulk eval runs (>10 cases) are restricted in demo sandboxes; create a small custom dataset (<=10 cases) or sign in to a workspace"))
			return
		}
	}
	judgeEnabled := true
	if req.JudgeEnabled != nil {
		judgeEnabled = *req.JudgeEnabled
	}
	detail, err := h.svc.RunExperiment(r.Context(), p.WorkspaceID, evalstudio.RunExperimentInput{
		DatasetID:      dsID,
		CandidateName:  req.CandidateName,
		ModelSlot:      req.ModelSlot,
		PromptOverride: req.PromptOverride,
		JudgeEnabled:   judgeEnabled,
		CreatedBy:      &p.SubjectID,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "eval.run_experiment", "eval_run", uuid.UUID(detail.Run.ID.Bytes).String(), map[string]any{
			"candidate":         detail.Run.CandidateName,
			"decision":          detail.Run.Decision,
			"avg_score":         detail.Run.AvgScore,
			"critical_failures": detail.Run.CriticalFailures,
		})
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (h *EvalStudioHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid run id"))
		return
	}
	detail, err := h.svc.GetRunDetail(r.Context(), p.WorkspaceID, runID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *EvalStudioHandler) CompareRuns(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	runAID, err := uuid.Parse(r.URL.Query().Get("run_a"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_run_a", "valid run_a query param is required"))
		return
	}
	runBID, err := uuid.Parse(r.URL.Query().Get("run_b"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_run_b", "valid run_b query param is required"))
		return
	}
	diff, err := h.svc.CompareRuns(r.Context(), p.WorkspaceID, runAID, runBID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (h *EvalStudioHandler) ReplayConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		ConversationID       string `json:"conversation_id"`
		CandidatePrompt      string `json:"candidate_prompt"`
		CandidateProfileSlug string `json:"candidate_profile_slug"`
		MaxTurns             int    `json:"max_turns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	convID, err := uuid.Parse(req.ConversationID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_conversation_id", "valid conversation_id is required"))
		return
	}
	res, err := h.svc.ReplayConversation(r.Context(), p.WorkspaceID, evalstudio.ReplayRequest{
		ConversationID:       convID,
		CandidatePrompt:      req.CandidatePrompt,
		CandidateProfileSlug: req.CandidateProfileSlug,
		MaxTurns:             req.MaxTurns,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
