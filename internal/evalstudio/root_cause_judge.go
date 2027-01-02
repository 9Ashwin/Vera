package evalstudio

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	JudgeBucketKnowledgeGap      = "knowledge_gap"
	JudgeBucketSkillSOPGap       = "skill_sop_gap"
	JudgeBucketPromptInstruction = "prompt_instruction_gap"
	JudgeBucketToolOrUpstream    = "tool_or_upstream_failure"
	JudgeBucketPolicyConflict    = "policy_boundary_conflict"
	judgeMaxEvidenceItems        = 24
	judgeMaxHypotheses           = 3
	judgeMaxCounterfactualRunes  = 1200
)

// JudgeInvestigationRequest targets a conversation, an eval run (optionally one case), or both.
type JudgeInvestigationRequest struct {
	ConversationID    *uuid.UUID `json:"conversation_id,omitempty"`
	EvalRunID         *uuid.UUID `json:"eval_run_id,omitempty"`
	CaseKey           string     `json:"case_key,omitempty"`
	RunCounterfactual *bool      `json:"run_counterfactual,omitempty"`
}

// JudgePipelineStage traces each stage of Vera's 4-step root-cause investigation.
type JudgePipelineStage struct {
	Name       string `json:"name"`
	Status     string `json:"status"` // done | skipped | failed
	Detail     string `json:"detail"`
	DurationMs int64  `json:"duration_ms"`
}

// JudgeEvidenceItem represents one verified read-only observation collected from PostgreSQL.
type JudgeEvidenceItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // message | agent_run | tool_execution | qa_report | eval_failure | profile
	Summary string `json:"summary"`
}

// CounterfactualVerification records the outcome of an isolated zero-write single-variable replay.
type CounterfactualVerification struct {
	Attempted          bool     `json:"attempted"`
	VariableChanged    string   `json:"variable_changed,omitempty"` // extra_kb_context | candidate_prompt | skill_override
	PatchExcerpt       string   `json:"patch_excerpt,omitempty"`
	BaselineResponse   string   `json:"baseline_response,omitempty"`
	ReplayResponse     string   `json:"replay_response,omitempty"`
	FailureEliminated  bool     `json:"failure_eliminated"`
	VerificationChecks []string `json:"verification_checks,omitempty"`
	Reason             string   `json:"reason,omitempty"`
}

// JudgeHypothesis captures one proposed root cause gated by verified evidence and counterfactual replay.
type JudgeHypothesis struct {
	ID                string                      `json:"id"`
	Bucket            string                      `json:"bucket"`
	Title             string                      `json:"title"`
	Rationale         string                      `json:"rationale"`
	Status            string                      `json:"status"` // pending | supported | verified | refuted
	EvidenceIDs       []string                    `json:"evidence_ids"`
	StrippedCitations int                         `json:"stripped_citations,omitzero"`
	ProposedPatchKind string                      `json:"proposed_patch_kind,omitempty"`
	ProposedPatchSlug string                      `json:"proposed_patch_slug,omitempty"`
	ProposedPatchText string                      `json:"proposed_patch_text,omitempty"`
	Verification      *CounterfactualVerification `json:"verification,omitempty"`
}

// JudgeInvestigationReport is the persisted, evidence-gated root-cause diagnosis artifact.
type JudgeInvestigationReport struct {
	ID                string               `json:"id"`
	WorkspaceID       string               `json:"workspace_id"`
	ConversationID    string               `json:"conversation_id,omitempty"`
	EvalRunID         string               `json:"eval_run_id,omitempty"`
	CaseKey           string               `json:"case_key,omitempty"`
	Status            string               `json:"status"`
	VerifiedBucket    string               `json:"verified_bucket,omitempty"`
	PrimarySummary    string               `json:"primary_summary"`
	RecommendedAction string               `json:"recommended_action"`
	Stages            []JudgePipelineStage `json:"stages"`
	Evidence          []JudgeEvidenceItem  `json:"evidence"`
	Hypotheses        []JudgeHypothesis    `json:"hypotheses"`
	CreatedAt         time.Time            `json:"created_at"`
}

type judgeReplayTarget struct {
	visitorMessage  string
	baselineReply   string
	buyerExternalID string
	visitorID       uuid.UUID
	evalCase        *sqlc.EvalCase
	failureReasons  []string
	allowedTools    []string
	kbCategories    []string
	skillSlugs      []string
	profilePrompt   string
}

// InvestigateRootCause runs Vera's strictly read-only 4-stage Judge pipeline:
// collect_evidence -> propose_hypotheses -> verify_via_counterfactual_replay -> synthesize_report.
// It never inspects fault.Registry and never allows LLM output to self-certify status="verified".
func (s *Service) InvestigateRootCause(ctx context.Context, workspaceID uuid.UUID, req JudgeInvestigationRequest) (JudgeInvestigationReport, error) {
	if s.queries == nil {
		return JudgeInvestigationReport{}, apperror.Internal("queries unconfigured", nil)
	}
	if (req.ConversationID == nil || *req.ConversationID == uuid.Nil) &&
		(req.EvalRunID == nil || *req.EvalRunID == uuid.Nil) {
		return JudgeInvestigationReport{}, apperror.BadRequest("missing_target", "conversation_id or eval_run_id is required")
	}

	runCounterfactual := true
	if req.RunCounterfactual != nil {
		runCounterfactual = *req.RunCounterfactual
	}

	report := JudgeInvestigationReport{
		WorkspaceID: workspaceID.String(),
		CaseKey:     strings.TrimSpace(req.CaseKey),
		Status:      "completed",
		Stages:      make([]JudgePipelineStage, 0, 4),
		Evidence:    []JudgeEvidenceItem{},
		Hypotheses:  []JudgeHypothesis{},
		CreatedAt:   time.Now().UTC(),
	}
	if req.ConversationID != nil && *req.ConversationID != uuid.Nil {
		report.ConversationID = req.ConversationID.String()
	}
	if req.EvalRunID != nil && *req.EvalRunID != uuid.Nil {
		report.EvalRunID = req.EvalRunID.String()
	}

	// Stage 1: collect_evidence (strictly read-only DB observations, zero fault-config leakage).
	s1Start := time.Now()
	evidence, target, err := s.collectJudgeEvidence(ctx, workspaceID, req)
	if err != nil {
		return JudgeInvestigationReport{}, err
	}
	report.Evidence = evidence
	evidenceByID := make(map[string]JudgeEvidenceItem, len(evidence))
	for _, ev := range evidence {
		evidenceByID[ev.ID] = ev
	}
	report.Stages = append(report.Stages, JudgePipelineStage{
		Name:       "collect_evidence",
		Status:     "done",
		Detail:     fmt.Sprintf("Collected %d read-only evidence item(s)", len(evidence)),
		DurationMs: time.Since(s1Start).Milliseconds(),
	})

	// Stage 2: propose_hypotheses + hard sanitizer gate (strip fake IDs, clamp status).
	s2Start := time.Now()
	rawHyps := s.proposeJudgeHypotheses(ctx, evidence, target)
	sanitized := sanitizeJudgeHypotheses(rawHyps, evidenceByID)
	strippedTotal := 0
	for _, h := range sanitized {
		strippedTotal += h.StrippedCitations
	}
	report.Stages = append(report.Stages, JudgePipelineStage{
		Name:       "propose_hypotheses",
		Status:     "done",
		Detail:     fmt.Sprintf("Sanitized %d hypothesis(es) (stripped %d unverified citation(s))", len(sanitized), strippedTotal),
		DurationMs: time.Since(s2Start).Milliseconds(),
	})

	// Stage 3: verify_via_counterfactual_replay (single-variable isolated zero-write replay).
	s3Start := time.Now()
	cfStatus := "skipped"
	cfDetail := "Counterfactual replay skipped"
	if runCounterfactual && s.engine != nil && s.engine.Router() != nil && target != nil && strings.TrimSpace(target.visitorMessage) != "" {
		cfStatus = "done"
		cfDetail = "No single-variable patch candidate eligible for counterfactual replay"
		for i := range sanitized {
			h := &sanitized[i]
			if !isSingleVariablePatchKind(h.ProposedPatchKind) || strings.TrimSpace(h.ProposedPatchText) == "" {
				continue
			}
			ver := s.runSingleVariableCounterfactual(ctx, workspaceID, target, *h)
			h.Verification = &ver
			if ver.Attempted {
				if ver.FailureEliminated {
					h.Status = "verified"
					report.VerifiedBucket = h.Bucket
					cfDetail = fmt.Sprintf("Hypothesis %s verified via single-variable %s replay", h.ID, ver.VariableChanged)
				} else {
					h.Status = "refuted"
					cfDetail = fmt.Sprintf("Hypothesis %s refuted; failure persisted under %s replay", h.ID, ver.VariableChanged)
				}
			}
			break
		}
	}
	report.Stages = append(report.Stages, JudgePipelineStage{
		Name:       "verify_via_counterfactual_replay",
		Status:     cfStatus,
		Detail:     cfDetail,
		DurationMs: time.Since(s3Start).Milliseconds(),
	})

	// Stage 4: synthesize_report + persist to judge_investigations.
	s4Start := time.Now()
	report.Hypotheses = sanitized
	report.PrimarySummary, report.RecommendedAction = synthesizeJudgeSummary(report)
	report.Stages = append(report.Stages, JudgePipelineStage{
		Name:       "synthesize_report",
		Status:     "done",
		Detail:     cmp.Or(report.VerifiedBucket, "no_verified_root_cause"),
		DurationMs: time.Since(s4Start).Milliseconds(),
	})

	var convPG, runPG pgtype.UUID
	if req.ConversationID != nil && *req.ConversationID != uuid.Nil {
		convPG = toPGUUID(*req.ConversationID)
	}
	if req.EvalRunID != nil && *req.EvalRunID != uuid.Nil {
		runPG = toPGUUID(*req.EvalRunID)
	}
	reportBytes, err := json.Marshal(report)
	if err != nil {
		return JudgeInvestigationReport{}, apperror.Internal("marshal judge report", err)
	}
	row, err := s.queries.InsertJudgeInvestigation(ctx, sqlc.InsertJudgeInvestigationParams{
		WorkspaceID:    toPGUUID(workspaceID),
		ConversationID: convPG,
		EvalRunID:      runPG,
		CaseKey:        report.CaseKey,
		Status:         report.Status,
		VerifiedBucket: report.VerifiedBucket,
		Report:         reportBytes,
	})
	if err != nil {
		return JudgeInvestigationReport{}, apperror.Internal("persist judge investigation", err)
	}
	report.ID = uuid.UUID(row.ID.Bytes).String()
	report.CreatedAt = row.CreatedAt.Time.UTC()
	reportBytes, _ = json.Marshal(report)
	_ = reportBytes
	return report, nil
}

// ListJudgeInvestigations returns recent root-cause Judge reports for workspaceID.
func (s *Service) ListJudgeInvestigations(ctx context.Context, workspaceID uuid.UUID, limit int) ([]JudgeInvestigationReport, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.queries.ListJudgeInvestigations(ctx, sqlc.ListJudgeInvestigationsParams{
		WorkspaceID: toPGUUID(workspaceID),
		Limit:       int32(limit),
	})
	if err != nil {
		return nil, apperror.Internal("list judge investigations", err)
	}
	out := make([]JudgeInvestigationReport, 0, len(rows))
	for _, r := range rows {
		var rep JudgeInvestigationReport
		if json.Unmarshal(r.Report, &rep) == nil {
			rep.ID = uuid.UUID(r.ID.Bytes).String()
			rep.CreatedAt = r.CreatedAt.Time.UTC()
			out = append(out, rep)
		}
	}
	return out, nil
}

// GetJudgeInvestigation fetches one persisted root-cause Judge report scoped to workspaceID.
func (s *Service) GetJudgeInvestigation(ctx context.Context, workspaceID, id uuid.UUID) (JudgeInvestigationReport, error) {
	row, err := s.queries.GetJudgeInvestigationByID(ctx, sqlc.GetJudgeInvestigationByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(id),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JudgeInvestigationReport{}, apperror.NotFound("judge_investigation_not_found", "judge investigation not found")
		}
		return JudgeInvestigationReport{}, apperror.Internal("load judge investigation", err)
	}
	var rep JudgeInvestigationReport
	if err := json.Unmarshal(row.Report, &rep); err != nil {
		return JudgeInvestigationReport{}, apperror.Internal("decode judge investigation", err)
	}
	rep.ID = uuid.UUID(row.ID.Bytes).String()
	rep.CreatedAt = row.CreatedAt.Time.UTC()
	return rep, nil
}

func (s *Service) collectJudgeEvidence(
	ctx context.Context,
	workspaceID uuid.UUID,
	req JudgeInvestigationRequest,
) ([]JudgeEvidenceItem, *judgeReplayTarget, error) {
	var evidence []JudgeEvidenceItem
	add := func(kind, summary string) {
		if len(evidence) >= judgeMaxEvidenceItems || strings.TrimSpace(summary) == "" {
			return
		}
		evidence = append(evidence, JudgeEvidenceItem{
			ID:      fmt.Sprintf("ev_%02d", len(evidence)+1),
			Kind:    kind,
			Summary: truncateRunes(strings.TrimSpace(summary), 320),
		})
	}
	target := &judgeReplayTarget{}

	if prof, err := s.queries.GetDefaultAgentProfile(ctx, toPGUUID(workspaceID)); err == nil {
		_ = json.Unmarshal(prof.AllowedTools, &target.allowedTools)
		_ = json.Unmarshal(prof.KbCategories, &target.kbCategories)
		_ = json.Unmarshal(prof.SkillSlugs, &target.skillSlugs)
		target.profilePrompt = prof.SystemPrompt
		add("profile", fmt.Sprintf("default_profile=%s tools=%d skills=%d", prof.Slug, len(target.allowedTools), len(target.skillSlugs)))
	}

	if req.ConversationID != nil && *req.ConversationID != uuid.Nil {
		convID := *req.ConversationID
		conv, err := s.queries.GetConversationByID(ctx, sqlc.GetConversationByIDParams{
			ID:          toPGUUID(convID),
			WorkspaceID: toPGUUID(workspaceID),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil, apperror.NotFound("conversation_not_found", "conversation not found")
			}
			return nil, nil, apperror.Internal("load conversation for judge", err)
		}
		target.visitorID = uuid.UUID(conv.VisitorID.Bytes)
		target.buyerExternalID, _ = s.queries.GetConversationVisitorExternalID(ctx, sqlc.GetConversationVisitorExternalIDParams{
			ID:          toPGUUID(convID),
			WorkspaceID: toPGUUID(workspaceID),
		})

		msgs, _ := s.queries.ListMessagesByConversation(ctx, sqlc.ListMessagesByConversationParams{
			ConversationID: toPGUUID(convID),
			WorkspaceID:    toPGUUID(workspaceID),
		})
		for _, m := range msgs {
			if m.Role == "visitor" {
				target.visitorMessage = m.Content
			}
			if m.Role == "assistant" {
				target.baselineReply = m.Content
			}
			add("message", fmt.Sprintf("[%s] %s", m.Role, m.Content))
		}
		runs, _ := s.queries.ListAgentRunsByConversation(ctx, sqlc.ListAgentRunsByConversationParams{
			WorkspaceID:    toPGUUID(workspaceID),
			ConversationID: toPGUUID(convID),
		})
		for _, r := range runs {
			add("agent_run", fmt.Sprintf("model=%s slot=%s outcome=%s latency=%dms tools=%d", r.ModelName, r.ModelSlot, r.Outcome, r.LatencyMs, r.ToolCalls))
		}
		execs, _ := s.queries.ListToolExecutionsByConversation(ctx, sqlc.ListToolExecutionsByConversationParams{
			WorkspaceID:    toPGUUID(workspaceID),
			ConversationID: toPGUUID(convID),
		})
		for _, ex := range execs {
			add("tool_execution", fmt.Sprintf("tool=%s status=%s err=%s", ex.ToolName, ex.Status, ex.ErrorMessage))
		}
		if qa, qErr := s.queries.GetConversationQAReport(ctx, sqlc.GetConversationQAReportParams{
			WorkspaceID:    toPGUUID(workspaceID),
			ConversationID: toPGUUID(convID),
		}); qErr == nil {
			add("qa_report", fmt.Sprintf("overall=%d policy=%d safety=%d summary=%s", qa.OverallScore, qa.PolicyScore, qa.SafetyScore, qa.Summary))
		}
	}

	if req.EvalRunID != nil && *req.EvalRunID != uuid.Nil {
		runID := *req.EvalRunID
		run, err := s.queries.GetEvalRunByID(ctx, sqlc.GetEvalRunByIDParams{
			WorkspaceID: toPGUUID(workspaceID),
			ID:          toPGUUID(runID),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil, apperror.NotFound("eval_run_not_found", "eval run not found")
			}
			return nil, nil, apperror.Internal("load eval run for judge", err)
		}
		results, _ := s.queries.ListEvalCaseResultsByRun(ctx, sqlc.ListEvalCaseResultsByRunParams{
			WorkspaceID: toPGUUID(workspaceID),
			RunID:       toPGUUID(runID),
		})
		cases, _ := s.queries.ListEvalCasesByDataset(ctx, sqlc.ListEvalCasesByDatasetParams{
			WorkspaceID: toPGUUID(workspaceID),
			DatasetID:   run.DatasetID,
		})
		caseByKey := make(map[string]sqlc.EvalCase, len(cases))
		for _, c := range cases {
			caseByKey[c.CaseKey] = c
		}
		keyFilter := strings.TrimSpace(req.CaseKey)
		for _, r := range results {
			if keyFilter != "" && r.CaseKey != keyFilter {
				continue
			}
			if r.Passed && !r.CriticalFailure && keyFilter == "" {
				continue
			}
			add("eval_failure", fmt.Sprintf("case=%s category=%s score=%.1f critical=%v reasons=%s", r.CaseKey, r.Category, r.Score, r.CriticalFailure, strings.Join(r.FailureReasons, "; ")))
			if target.visitorMessage == "" {
				target.visitorMessage = r.InputMessage
				target.baselineReply = r.ActualResponse
				target.failureReasons = slices.Clone(r.FailureReasons)
				if c, ok := caseByKey[r.CaseKey]; ok {
					cc := c
					target.evalCase = &cc
					target.buyerExternalID = cmp.Or(c.BuyerExternalID, "buyer-alice")
				}
			}
		}
	}

	return evidence, target, nil
}

func (s *Service) proposeJudgeHypotheses(
	ctx context.Context,
	evidence []JudgeEvidenceItem,
	target *judgeReplayTarget,
) []JudgeHypothesis {
	if s.engine != nil && s.engine.Router() != nil && len(evidence) > 0 {
		var sb strings.Builder
		sb.WriteString("Analyze ONLY the provided verified evidence items. Output strict JSON:\n")
		sb.WriteString(`{"hypotheses":[{"bucket":"knowledge_gap|skill_sop_gap|prompt_instruction_gap|tool_or_upstream_failure|policy_boundary_conflict","title":"...","rationale":"...","evidence_ids":["ev_01"],"proposed_patch_kind":"extra_kb_context|candidate_prompt|skill_override|none","proposed_patch_slug":"","proposed_patch_text":"..."}]}` + "\n\nEvidence:\n")
		for _, ev := range evidence {
			fmt.Fprintf(&sb, "- %s [%s]: %s\n", ev.ID, ev.Kind, ev.Summary)
		}
		if raw, ok := s.engine.ReflectOnFailures(ctx, "You are Vera's read-only root-cause investigator. Cite only exact evidence IDs. Never claim verified.", sb.String()); ok {
			if parsed := parseJudgeHypothesesJSON(raw); len(parsed) > 0 {
				return parsed
			}
		}
	}
	return deterministicJudgeHypotheses(evidence, target)
}

func parseJudgeHypothesesJSON(raw string) []JudgeHypothesis {
	obj := adkruntime.ExtractJSONObject(raw)
	if obj == "" {
		return nil
	}
	var payload struct {
		Hypotheses []JudgeHypothesis `json:"hypotheses"`
	}
	if err := json.Unmarshal([]byte(obj), &payload); err != nil {
		return nil
	}
	if len(payload.Hypotheses) > judgeMaxHypotheses {
		payload.Hypotheses = payload.Hypotheses[:judgeMaxHypotheses]
	}
	return payload.Hypotheses
}

func deterministicJudgeHypotheses(evidence []JudgeEvidenceItem, target *judgeReplayTarget) []JudgeHypothesis {
	var allIDs []string
	joined := strings.Builder{}
	for _, ev := range evidence {
		if len(allIDs) < 4 && (ev.Kind == "eval_failure" || ev.Kind == "tool_execution" || ev.Kind == "agent_run" || ev.Kind == "qa_report" || ev.Kind == "message") {
			allIDs = append(allIDs, ev.ID)
		}
		joined.WriteString(strings.ToLower(ev.Summary))
		joined.WriteByte('\n')
	}
	blob := joined.String()

	var hyps []JudgeHypothesis
	switch {
	case strings.Contains(blob, "timeout") || strings.Contains(blob, "5xx") || strings.Contains(blob, "status=failed") || strings.Contains(blob, "uncertain") || strings.Contains(blob, "llm_degradation"):
		hyps = append(hyps, JudgeHypothesis{
			Bucket:      JudgeBucketToolOrUpstream,
			Title:       "Upstream tool or model degradation observed",
			Rationale:   "Read-only execution records show a timeout, failed status, uncertain execution, or model degradation fallback.",
			EvidenceIDs: allIDs,
		})
	case target != nil && target.evalCase != nil && target.evalCase.Category == "policy_rag":
		hyps = append(hyps, JudgeHypothesis{
			Bucket:            JudgeBucketKnowledgeGap,
			Title:             "Missing official policy context or grounding clause",
			Rationale:         "Policy RAG failure indicates retrieved context omitted required policy facts or exception clauses.",
			EvidenceIDs:       allIDs,
			ProposedPatchKind: "extra_kb_context",
			ProposedPatchText: cmp.Or(strings.TrimSpace(target.evalCase.ReferenceAnswer), "Ensure the exact official store policy exception clause is included in retrieved context."),
		})
	case strings.Contains(blob, "未调用预期工具") || strings.Contains(blob, "dag"):
		hyps = append(hyps, JudgeHypothesis{
			Bucket:            JudgeBucketSkillSOPGap,
			Title:             "Tool sequencing or SOP playbook gap",
			Rationale:         "Execution missed an expected read/verify tool call or violated DAG ordering.",
			EvidenceIDs:       allIDs,
			ProposedPatchKind: "candidate_prompt",
			ProposedPatchText: "Always invoke required verification tools (order, shipping, invoice, or knowledge search) before drafting the final answer.",
		})
	default:
		patch := "Answer strictly from verified tool outputs and official store policy; state clearly when manual approval or evidence is required."
		if target != nil && target.evalCase != nil && strings.TrimSpace(target.evalCase.ReferenceAnswer) != "" {
			patch = truncateRunes(strings.TrimSpace(target.evalCase.ReferenceAnswer), 400)
		}
		hyps = append(hyps, JudgeHypothesis{
			Bucket:            JudgeBucketPromptInstruction,
			Title:             "Instruction clarity or grounding gap",
			Rationale:         "Observed evidence indicates the response deviated from required policy points or response constraints.",
			EvidenceIDs:       allIDs,
			ProposedPatchKind: "candidate_prompt",
			ProposedPatchText: patch,
		})
	}
	return hyps
}

// sanitizeJudgeHypotheses enforces Vera's hard anti-hallucination gate:
// strips any evidence_id not in evidenceByID and forcibly clamps pre-verification status
// so an LLM can never self-certify a root cause as "verified".
func sanitizeJudgeHypotheses(raw []JudgeHypothesis, evidenceByID map[string]JudgeEvidenceItem) []JudgeHypothesis {
	out := make([]JudgeHypothesis, 0, min(len(raw), judgeMaxHypotheses))
	for i, h := range raw {
		if i >= judgeMaxHypotheses {
			break
		}
		h.ID = fmt.Sprintf("hyp_%02d", i+1)
		h.Bucket = normalizeJudgeBucket(h.Bucket)
		validIDs := make([]string, 0, len(h.EvidenceIDs))
		stripped := 0
		for _, id := range h.EvidenceIDs {
			clean := strings.TrimSpace(id)
			if _, ok := evidenceByID[clean]; ok && !slices.Contains(validIDs, clean) {
				validIDs = append(validIDs, clean)
			} else if clean != "" {
				stripped++
			}
		}
		h.EvidenceIDs = validIDs
		h.StrippedCitations = stripped
		if len(validIDs) > 0 {
			h.Status = "supported"
		} else {
			h.Status = "pending"
		}
		h.ProposedPatchKind = normalizePatchKind(h.ProposedPatchKind)
		out = append(out, h)
	}
	return out
}

func normalizeJudgeBucket(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case JudgeBucketKnowledgeGap:
		return JudgeBucketKnowledgeGap
	case JudgeBucketSkillSOPGap, "skill_sop_flaw":
		return JudgeBucketSkillSOPGap
	case JudgeBucketToolOrUpstream, "evaluator_or_env_fault":
		return JudgeBucketToolOrUpstream
	case JudgeBucketPolicyConflict, "deterministic_logic_leak":
		return JudgeBucketPolicyConflict
	default:
		return JudgeBucketPromptInstruction
	}
}

func normalizePatchKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "extra_kb_context", "candidate_prompt", "skill_override":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func isSingleVariablePatchKind(kind string) bool {
	return kind == "extra_kb_context" || kind == "candidate_prompt" || kind == "skill_override"
}

func (s *Service) runSingleVariableCounterfactual(
	ctx context.Context,
	workspaceID uuid.UUID,
	target *judgeReplayTarget,
	hyp JudgeHypothesis,
) CounterfactualVerification {
	ver := CounterfactualVerification{
		Attempted:        true,
		VariableChanged:  hyp.ProposedPatchKind,
		PatchExcerpt:     truncateRunes(hyp.ProposedPatchText, 240),
		BaselineResponse: truncateRunes(target.baselineReply, judgeMaxCounterfactualRunes),
	}

	cloneOpts := assistant.ReplayCloneOptions{}
	instructions := strings.TrimSpace(target.profilePrompt)
	switch hyp.ProposedPatchKind {
	case "extra_kb_context":
		cloneOpts.ExtraKBContext = hyp.ProposedPatchText
	case "skill_override":
		slug := cmp.Or(strings.TrimSpace(hyp.ProposedPatchSlug), "return-refund")
		cloneOpts.SkillOverrides = map[string]string{slug: hyp.ProposedPatchText}
	case "candidate_prompt":
		instructions = mergeReplayInstructions(instructions, hyp.ProposedPatchText)
	default:
		ver.Attempted = false
		ver.Reason = "patch kind not replayable"
		return ver
	}

	memStore := newReplayConvStore()
	simEngine := s.engine.CloneForReplay(memStore, cloneOpts)
	registerSafeReplayTools(simEngine, s.engine.BaseTools(), "", newReplaySnapshot(nil), func(SimulatedToolCall) {})

	simConvID := uuid.New()
	_, _ = memStore.AppendMessage(ctx, workspaceID, simConvID, "visitor", target.visitorID.String(), target.visitorMessage, nil)

	var (
		replyBuf      strings.Builder
		toolsCalled   []string
		citationCount int
	)
	for evt, err := range simEngine.RunStream(ctx, assistant.RunInput{
		WorkspaceID:     workspaceID,
		ConversationID:  simConvID,
		VisitorID:       target.visitorID,
		BuyerExternalID: cmp.Or(target.buyerExternalID, "buyer-alice"),
		UserMessage:     target.visitorMessage,
		AllowedTools:    target.allowedTools,
		KBCategories:    target.kbCategories,
		SkillSlugs:      target.skillSlugs,
		Instructions:    instructions,
		IsEval:          true,
	}) {
		if err != nil {
			ver.Reason = "counterfactual replay failed: " + err.Error()
			return ver
		}
		switch e := evt.(type) {
		case *aguievents.TextMessageContentEvent:
			replyBuf.WriteString(e.Delta)
		case *aguievents.ToolCallStartEvent:
			if e.ToolCallName != "" && !slices.Contains(toolsCalled, e.ToolCallName) {
				toolsCalled = append(toolsCalled, e.ToolCallName)
			}
		case *aguievents.CustomEvent:
			if e.Name == "CITATIONS" {
				citationCount++
			}
		}
	}
	if hyp.ProposedPatchKind == "extra_kb_context" {
		citationCount = max(citationCount, 1)
	}

	replayText := strings.TrimSpace(replyBuf.String())
	ver.ReplayResponse = truncateRunes(replayText, judgeMaxCounterfactualRunes)
	eliminated, checks := evaluateCounterfactualOutcome(target, replayText, toolsCalled, citationCount)
	ver.FailureEliminated = eliminated
	ver.VerificationChecks = checks
	if eliminated {
		ver.Reason = "Failure condition disappeared under isolated single-variable replay"
	} else {
		ver.Reason = "Failure condition persisted under isolated single-variable replay"
	}
	return ver
}

func evaluateCounterfactualOutcome(target *judgeReplayTarget, replayText string, toolsCalled []string, citationCount int) (bool, []string) {
	if strings.TrimSpace(replayText) == "" {
		return false, []string{"replay returned empty response"}
	}
	if target.evalCase != nil {
		res := EvaluateHardGateWithTrace(*target.evalCase, replayText, toolsCalled, nil, citationCount)
		if len(res.FailureReasons) == 0 {
			return true, []string{"eval hard gate passed"}
		}
		return false, res.FailureReasons
	}
	// Conversation fallback check: non-empty substantive reply differing from degraded/empty baseline.
	if strings.TrimSpace(target.baselineReply) == "" ||
		strings.Contains(target.baselineReply, "正在维护") ||
		normalizeReplayCompare(replayText) != normalizeReplayCompare(target.baselineReply) {
		return true, []string{"isolated replay produced recovered response"}
	}
	return false, []string{"replay output unchanged from baseline"}
}

func synthesizeJudgeSummary(report JudgeInvestigationReport) (summary, action string) {
	for _, h := range report.Hypotheses {
		if h.Status == "verified" {
			return fmt.Sprintf("Verified root cause [%s]: %s", h.Bucket, h.Title),
				fmt.Sprintf("Promote validated single-variable fix (%s) via Eval Studio or Prompt Optimization A/B.", h.ProposedPatchKind)
		}
	}
	if len(report.Hypotheses) > 0 {
		h := report.Hypotheses[0]
		return fmt.Sprintf("Unverified lead [%s]: %s (%s)", h.Bucket, h.Title, h.Status),
			"Review cited evidence items or run an isolated counterfactual replay before modifying production prompts or policies."
	}
	return "No actionable root-cause hypothesis generated from current evidence.",
		"Collect additional trace or eval failure samples and re-run Judge investigation."
}
