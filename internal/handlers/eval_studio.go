package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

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
		DatasetID      string            `json:"dataset_id"`
		CandidateName  string            `json:"candidate_name"`
		ModelSlot      string            `json:"model_slot"`
		PromptOverride string            `json:"prompt_override"`
		JudgeEnabled   *bool             `json:"judge_enabled"`
		Trials         int               `json:"trials"`
		Splits         []string          `json:"splits"`
		SkillOverrides map[string]string `json:"skill_overrides"`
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
	trials := req.Trials
	if h.authSvc != nil && h.authSvc.IsSandboxWorkspace(r.Context(), p.WorkspaceID) {
		if cases, cErr := h.svc.ListCases(r.Context(), p.WorkspaceID, dsID); cErr == nil && len(cases) > 10 {
			apperror.WriteHTTP(w, apperror.Forbidden("sandbox_eval_limit", "bulk eval runs (>10 cases) are restricted in demo sandboxes; create a small custom dataset (<=10 cases) or sign in to a workspace"))
			return
		}
		if trials > 1 {
			trials = 1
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
		SkillOverrides: req.SkillOverrides,
		Splits:         req.Splits,
		Trials:         trials,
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
			"pass_at_k":         detail.Run.PassAtK,
			"pass_pow_k":        detail.Run.PassPowK,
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
		FaultInjection       string `json:"fault_injection"`
		RefreshSnapshot      bool   `json:"refresh_snapshot"`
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
		FaultInjection:       req.FaultInjection,
		RefreshSnapshot:      req.RefreshSnapshot,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *EvalStudioHandler) RunCalibration(w http.ResponseWriter, r *http.Request) {
	report := evalstudio.RunPoisonCalibration(r.Context())
	writeJSON(w, http.StatusOK, report)
}

func (h *EvalStudioHandler) RunRedTeam(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req evalstudio.RedTeamRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if h.authSvc != nil && h.authSvc.IsSandboxWorkspace(r.Context(), p.WorkspaceID) {
		if req.MaxScenarios <= 0 || req.MaxScenarios > 2 {
			req.MaxScenarios = 2
		}
		req.AutoPromoteFailures = false
	}
	report, err := h.svc.RunRedTeamProbe(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *EvalStudioHandler) RunRSICycle(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req evalstudio.RSICycleRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if h.authSvc != nil && h.authSvc.IsSandboxWorkspace(r.Context(), p.WorkspaceID) {
		if req.Trials <= 0 || req.Trials > 1 {
			req.Trials = 1
		}
		req.AutoPromote = false
	}
	detail, err := h.svc.RunRSICycle(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "eval.rsi_cycle", "rsi_cycle", uuid.UUID(detail.Cycle.ID.Bytes).String(), map[string]any{
			"status":        detail.Cycle.Status,
			"auto_promoted": detail.Cycle.AutoPromoted,
			"target_kind":   detail.Cycle.PatchTargetKind,
			"target_slug":   detail.Cycle.PatchTargetSlug,
		})
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (h *EvalStudioHandler) ListRSICycles(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	cycles, err := h.svc.ListRSICycles(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list rsi cycles", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cycles": cycles})
}

func (h *EvalStudioHandler) ListRSIRevisions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	revs, err := h.svc.ListRSIRevisions(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list rsi revisions", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (h *EvalStudioHandler) RollbackRSIRevision(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	revID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid revision id"))
		return
	}
	res, err := h.svc.RollbackRSIRevision(r.Context(), p.WorkspaceID, revID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil && res.RolledBack {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "eval.rsi_rollback", "rsi_artifact_revision", revID.String(), map[string]any{
			"artifact_kind": res.Revision.ArtifactKind,
			"artifact_slug": res.Revision.ArtifactSlug,
			"version_num":   res.Revision.VersionNum,
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func principalReviewer(p auth.Principal) string {
	for _, v := range []string{p.Name, p.Email} {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return "operator"
}

// OptimizePrompt runs a badcase -> candidate prompt -> regression experiment.
func (h *EvalStudioHandler) OptimizePrompt(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req evalstudio.PromptOptimizationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.svc.OptimizePromptFromBadcases(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ListPromptOptimizations returns in-memory prompt optimization experiments.
func (h *EvalStudioHandler) ListPromptOptimizations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"experiments": h.svc.ListPromptOptimizations(p.WorkspaceID)})
}

// ReviewPromptOptimization approves or rejects a validated candidate prompt.
func (h *EvalStudioHandler) ReviewPromptOptimization(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	exp, err := h.svc.ReviewPromptOptimization(p.WorkspaceID, chi.URLParam(r, "id"), principalReviewer(p), req.Approve, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// PromotePromptOptimization applies an approved candidate prompt to the default Agent Profile.
func (h *EvalStudioHandler) PromotePromptOptimization(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	exp, err := h.svc.PromotePromptOptimization(r.Context(), p.WorkspaceID, chi.URLParam(r, "id"), principalReviewer(p))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// RollbackPromptOptimization restores the baseline prompt on the default Agent Profile.
func (h *EvalStudioHandler) RollbackPromptOptimization(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	exp, err := h.svc.RollbackPromptOptimization(r.Context(), p.WorkspaceID, chi.URLParam(r, "id"), principalReviewer(p), req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// ListJudgeInvestigations returns recent evidence-gated root-cause Judge reports.
func (h *EvalStudioHandler) ListJudgeInvestigations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.svc.ListJudgeInvestigations(r.Context(), p.WorkspaceID, 20)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"investigations": rows})
}

// GetJudgeInvestigation fetches a single root-cause Judge investigation report.
func (h *EvalStudioHandler) GetJudgeInvestigation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid investigation id"))
		return
	}
	rep, err := h.svc.GetJudgeInvestigation(r.Context(), p.WorkspaceID, id)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// RunJudgeInvestigation runs Vera's read-only 4-stage root-cause Judge with counterfactual verification.
func (h *EvalStudioHandler) RunJudgeInvestigation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		ConversationID    string `json:"conversation_id"`
		EvalRunID         string `json:"eval_run_id"`
		CaseKey           string `json:"case_key"`
		RunCounterfactual *bool  `json:"run_counterfactual"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	var convPtr, runPtr *uuid.UUID
	if trimmed := strings.TrimSpace(req.ConversationID); trimmed != "" {
		parsed, err := uuid.Parse(trimmed)
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_conversation_id", "invalid conversation_id"))
			return
		}
		convPtr = &parsed
	}
	if trimmed := strings.TrimSpace(req.EvalRunID); trimmed != "" {
		parsed, err := uuid.Parse(trimmed)
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_eval_run_id", "invalid eval_run_id"))
			return
		}
		runPtr = &parsed
	}
	rep, err := h.svc.InvestigateRootCause(r.Context(), p.WorkspaceID, evalstudio.JudgeInvestigationRequest{
		ConversationID:    convPtr,
		EvalRunID:         runPtr,
		CaseKey:           req.CaseKey,
		RunCounterfactual: req.RunCounterfactual,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "eval.judge_investigate", "judge_investigation", rep.ID, map[string]any{
			"verified_bucket": rep.VerifiedBucket,
			"hypotheses":      len(rep.Hypotheses),
		})
	}
	writeJSON(w, http.StatusCreated, rep)
}

// StartPromptOnlineAB enables conversation-sticky 50/50 online A/B traffic for a validated prompt experiment.
func (h *EvalStudioHandler) StartPromptOnlineAB(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	exp, err := h.svc.StartPromptOnlineAB(r.Context(), p.WorkspaceID, chi.URLParam(r, "id"), principalReviewer(p))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// StopPromptOnlineAB halts live online A/B traffic for a running prompt experiment.
func (h *EvalStudioHandler) StopPromptOnlineAB(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	exp, err := h.svc.StopPromptOnlineAB(r.Context(), p.WorkspaceID, chi.URLParam(r, "id"), principalReviewer(p))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// GetPromptOnlineABReport aggregates live online conversation outcomes per variant.
func (h *EvalStudioHandler) GetPromptOnlineABReport(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rep, err := h.svc.GetPromptOnlineABReport(r.Context(), p.WorkspaceID, chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
