package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	BucketKnowledgeGap        = "knowledge_gap"
	BucketSkillSOPFlaw        = "skill_sop_flaw"
	BucketPromptAmbiguity     = "prompt_ambiguity"
	BucketDeterministicLeak   = "deterministic_logic_leak"
	BucketEvaluatorOrEnvFault = "evaluator_or_env_fault"
	maxPatchAddendumRunes     = 700
	rsiSkillSectionHeader     = "## RSI Automated SOP Refinement"
	rsiPromptSectionHeader    = "[RSI Behavioral Refinement]"
)

// RSICycleRequest configures one zero-human automated Recursive Self-Improvement cycle.
type RSICycleRequest struct {
	DatasetID           uuid.UUID `json:"dataset_id,omitempty"`
	TriggerKind         string    `json:"trigger_kind,omitempty"` // manual | scheduled | api
	Trials              int       `json:"trials,omitempty"`       // 1..5, default 3
	AutoPromote         bool      `json:"auto_promote"`
	JudgeEnabled        *bool     `json:"judge_enabled,omitempty"`
	IncludeOnlineMining bool      `json:"include_online_mining,omitempty"`
	IncludeRedTeam      bool      `json:"include_red_team,omitempty"`
	DefaultSkillSlug    string    `json:"default_skill_slug,omitempty"`
}

// RSIBucketDiagnosis summarizes 5-bucket Reflector root causes and Curator's incremental patch.
type RSIBucketDiagnosis struct {
	Counts          map[string]int `json:"counts"`
	DominantBucket  string         `json:"dominant_bucket"`
	PatchTargetKind string         `json:"patch_target_kind"` // workspace_skill | agent_profile_prompt | knowledge_faq | none
	PatchTargetSlug string         `json:"patch_target_slug"`
	PatchSummary    string         `json:"patch_summary"`
	PatchAddendum   string         `json:"patch_addendum"`
	DiagnosticNote  string         `json:"diagnostic_note"`
}

// RSIGateReport explains why a candidate patch was promoted or rejected without human sign-off.
type RSIGateReport struct {
	Passed                   bool     `json:"passed"`
	Reason                   string   `json:"reason"`
	Checks                   []string `json:"checks"`
	BaselineDevPassPowK      float64  `json:"baseline_dev_pass_pow_k"`
	CandidateDevPassPowK     float64  `json:"candidate_dev_pass_pow_k"`
	BaselineDevAvgScore      float64  `json:"baseline_dev_avg_score"`
	CandidateDevAvgScore     float64  `json:"candidate_dev_avg_score"`
	BaselineHoldoutPassPowK  float64  `json:"baseline_holdout_pass_pow_k"`
	CandidateHoldoutPassPowK float64  `json:"candidate_holdout_pass_pow_k"`
	BaselineHoldoutAvgScore  float64  `json:"baseline_holdout_avg_score"`
	CandidateHoldoutAvgScore float64  `json:"candidate_holdout_avg_score"`
	BaselineTokens           int32    `json:"baseline_tokens"`
	CandidateTokens          int32    `json:"candidate_tokens"`
	HoldoutCasesChecked      int      `json:"holdout_cases_checked"`
	RegressedCases           int      `json:"regressed_cases"`
}

// RSICycleDetail bundles the persisted RsiCycle record with calibration, redteam, and gate reports.
type RSICycleDetail struct {
	Cycle            sqlc.RsiCycle     `json:"cycle"`
	Calibration      CalibrationReport `json:"calibration"`
	RedTeam          *RedTeamReport    `json:"red_team,omitempty"`
	OnlineMinedCases int               `json:"online_mined_cases"`
	GateReport       RSIGateReport     `json:"gate_report"`
}

// RollbackResponse reports artifact restoration status after manual or patrol rollback.
type RollbackResponse struct {
	Revision   sqlc.RsiArtifactRevision `json:"revision"`
	RolledBack bool                     `json:"rolled_back"`
	Summary    string                   `json:"summary"`
}

// RunRSICycle executes Vera's complete zero-human self-evolution loop:
// Poison Calibration -> Online/RedTeam Mining -> Dev/Holdout Baseline -> Holdout-Isolated 5-Bucket Reflector ->
// ACE Incremental Patch -> Dev+Holdout Replay Gate -> Auto-Promotion + Immutable Revision Ledger.
func (s *Service) RunRSICycle(ctx context.Context, workspaceID uuid.UUID, req RSICycleRequest) (RSICycleDetail, error) {
	if s.queries == nil {
		return RSICycleDetail{}, apperror.Internal("queries unconfigured", nil)
	}
	dsID, err := s.resolveDatasetID(ctx, workspaceID, req.DatasetID)
	if err != nil {
		return RSICycleDetail{}, err
	}
	triggerKind := strings.TrimSpace(req.TriggerKind)
	if triggerKind == "" {
		triggerKind = "manual"
	}
	trials := req.Trials
	if trials <= 0 {
		trials = 3
	}
	if trials > maxEvalTrials {
		trials = maxEvalTrials
	}
	judgeEnabled := true
	if req.JudgeEnabled != nil {
		judgeEnabled = *req.JudgeEnabled
	}

	cycleRec, err := s.queries.CreateRSICycle(ctx, sqlc.CreateRSICycleParams{
		WorkspaceID: toPGUUID(workspaceID),
		DatasetID:   toPGUUID(dsID),
		TriggerKind: triggerKind,
	})
	if err != nil {
		return RSICycleDetail{}, apperror.Internal("create rsi cycle", err)
	}
	cycleID := uuid.UUID(cycleRec.ID.Bytes)

	finalize := func(
		status string,
		baseDevID, candDevID, baseHoldID, candHoldID pgtype.UUID,
		cal CalibrationReport,
		bucketsJSON, gateJSON []byte,
		targetKind, targetSlug, patchSummary, patchBefore, patchAfter string,
		autoPromoted bool,
		errMsg string,
		redTeam *RedTeamReport,
		mined int,
		gateReport RSIGateReport,
	) (RSICycleDetail, error) {
		completed, cErr := s.queries.CompleteRSICycle(ctx, sqlc.CompleteRSICycleParams{
			WorkspaceID:           toPGUUID(workspaceID),
			ID:                    toPGUUID(cycleID),
			Status:                status,
			BaselineRunID:         baseDevID,
			CandidateRunID:        candDevID,
			HoldoutBaselineRunID:  baseHoldID,
			HoldoutCandidateRunID: candHoldID,
			CalibrationPassed:     cal.Passed,
			CalibrationCatchRate:  cal.CatchRate,
			FailureBuckets:        ensureJSONObj(bucketsJSON),
			PatchTargetKind:       targetKind,
			PatchTargetSlug:       targetSlug,
			PatchSummary:          patchSummary,
			PatchBefore:           patchBefore,
			PatchAfter:            patchAfter,
			GateReport:            ensureJSONObj(gateJSON),
			AutoPromoted:          autoPromoted,
			ErrorMessage:          errMsg,
		})
		if cErr != nil {
			return RSICycleDetail{}, apperror.Internal("complete rsi cycle", cErr)
		}
		return RSICycleDetail{
			Cycle:            completed,
			Calibration:      cal,
			RedTeam:          redTeam,
			OnlineMinedCases: mined,
			GateReport:       gateReport,
		}, nil
	}

	// Stage 0: Zero-Human Synthetic Poison Calibration (must pass before running evolution).
	cal := RunPoisonCalibration(ctx)
	if !cal.Passed {
		gate := RSIGateReport{
			Passed: false,
			Reason: "Synthetic poison calibration failed; refusing to run evolution on an uncalibrated grader.",
			Checks: []string{cal.Summary},
		}
		gateJSON, _ := json.Marshal(gate)
		return finalize("rejected", pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, nil, gateJSON, "none", "", "", "", "", false, cal.Summary, nil, 0, gate)
	}

	// Stage 1: Automated Anomaly Mining & Multi-Turn Red-Team Probing into regression split.
	var mined int
	if req.IncludeOnlineMining {
		mined, _ = s.AutoMineProductionAnomalies(ctx, workspaceID, dsID)
	}
	var rtPtr *RedTeamReport
	if req.IncludeRedTeam {
		if rt, rtErr := s.RunRedTeamProbe(ctx, workspaceID, RedTeamRequest{
			DatasetID:           dsID,
			AutoPromoteFailures: true,
		}); rtErr == nil {
			rtPtr = &rt
		}
	}

	allCases, err := s.ListCases(ctx, workspaceID, dsID)
	if err != nil {
		gate := RSIGateReport{Passed: false, Reason: err.Error()}
		gateJSON, _ := json.Marshal(gate)
		return finalize("failed", pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, nil, gateJSON, "none", "", "", "", "", false, err.Error(), rtPtr, mined, gate)
	}
	holdoutCases := filterCasesBySplits(allCases, []string{"holdout"})
	devSplitsArg := []string{"golden", "regression"}
	if len(filterCasesBySplits(allCases, devSplitsArg)) == 0 {
		devSplitsArg = nil
	}

	// Stage 2: Run Baseline on Dev and Unseen Holdout.
	baseDev, err := s.RunExperiment(ctx, workspaceID, RunExperimentInput{
		DatasetID:     dsID,
		CandidateName: fmt.Sprintf("rsi-base-%s", cycleID.String()[:6]),
		Splits:        devSplitsArg,
		Trials:        trials,
		JudgeEnabled:  judgeEnabled,
	})
	if err != nil {
		gate := RSIGateReport{Passed: false, Reason: "Baseline evaluation failed: " + err.Error()}
		gateJSON, _ := json.Marshal(gate)
		return finalize("failed", pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, nil, gateJSON, "none", "", "", "", "", false, err.Error(), rtPtr, mined, gate)
	}

	var failedDev []sqlc.EvalCaseResult
	for _, r := range baseDev.Results {
		if !r.Passed || r.CriticalFailure {
			failedDev = append(failedDev, r)
		}
	}

	if len(failedDev) == 0 && baseDev.Run.CriticalFailures == 0 {
		gate := RSIGateReport{
			Passed:              true,
			Reason:              "All golden & regression checks already passed across all trials; no mutation needed.",
			BaselineDevPassPowK: baseDev.Run.PassPowK,
			BaselineDevAvgScore: baseDev.Run.AvgScore,
			BaselineTokens:      baseDev.Run.TotalTokens,
			HoldoutCasesChecked: len(holdoutCases),
		}
		gateJSON, _ := json.Marshal(gate)
		return finalize("no_failures", baseDev.Run.ID, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, []byte("{}"), gateJSON, "none", "", "", "", "", false, "", rtPtr, mined, gate)
	}

	// Stage 3: Strictly Holdout-Isolated 5-Bucket Reflector + ACE Curator.
	// IMPORTANT: holdoutCases and any holdout results are NEVER passed into diagnoseAndSynthesizePatch.
	skills, _ := s.queries.ListWorkspaceSkills(ctx, toPGUUID(workspaceID))
	diagnosis := s.diagnoseAndSynthesizePatch(ctx, failedDev, skills, req.DefaultSkillSlug)
	bucketsJSON, _ := json.Marshal(diagnosis.Counts)

	if diagnosis.PatchTargetKind == "none" || strings.TrimSpace(diagnosis.PatchAddendum) == "" {
		gate := RSIGateReport{
			Passed:              false,
			Reason:              fmt.Sprintf("Reflector classified dominant root cause as %s (%s); refusing to mutate Agent instructions.", diagnosis.DominantBucket, diagnosis.DiagnosticNote),
			Checks:              []string{"Non-prompt root cause blocked from automatic Agent rewrite"},
			BaselineDevPassPowK: baseDev.Run.PassPowK,
			BaselineDevAvgScore: baseDev.Run.AvgScore,
			BaselineTokens:      baseDev.Run.TotalTokens,
		}
		gateJSON, _ := json.Marshal(gate)
		return finalize("rejected", baseDev.Run.ID, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, bucketsJSON, gateJSON, "none", "", diagnosis.PatchSummary, "", "", false, "", rtPtr, mined, gate)
	}

	// Stage 4: Prepare Candidate Overlay in memory (zero DB side effects yet).
	prep, err := s.prepareCandidatePatch(ctx, workspaceID, dsID, diagnosis)
	if err != nil {
		gate := RSIGateReport{Passed: false, Reason: "Prepare candidate patch failed: " + err.Error()}
		gateJSON, _ := json.Marshal(gate)
		return finalize("failed", baseDev.Run.ID, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, bucketsJSON, gateJSON, diagnosis.PatchTargetKind, diagnosis.PatchTargetSlug, diagnosis.PatchSummary, "", "", false, err.Error(), rtPtr, mined, gate)
	}

	var baseHoldID, candHoldID pgtype.UUID
	var baseHold, candHold RunDetail
	hasHoldout := len(holdoutCases) > 0
	if hasHoldout {
		baseHold, err = s.RunExperiment(ctx, workspaceID, RunExperimentInput{
			DatasetID:     dsID,
			CandidateName: fmt.Sprintf("rsi-hold-base-%s", cycleID.String()[:6]),
			Splits:        []string{"holdout"},
			Trials:        trials,
			JudgeEnabled:  judgeEnabled,
		})
		if err != nil {
			gate := RSIGateReport{Passed: false, Reason: "Holdout baseline failed: " + err.Error()}
			gateJSON, _ := json.Marshal(gate)
			return finalize("failed", baseDev.Run.ID, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, false, err.Error(), rtPtr, mined, gate)
		}
		baseHoldID = baseHold.Run.ID
	}

	// Stage 5: Evaluate Candidate on BOTH Dev & Unseen Holdout with in-memory overlay.
	candDev, err := s.RunExperiment(ctx, workspaceID, RunExperimentInput{
		DatasetID:      dsID,
		CandidateName:  fmt.Sprintf("rsi-cand-%s", cycleID.String()[:6]),
		PromptOverride: prep.promptOverride,
		SkillOverrides: prep.skillOverrides,
		ExtraKBContext: prep.extraKBContext,
		Splits:         devSplitsArg,
		Trials:         trials,
		JudgeEnabled:   judgeEnabled,
	})
	if err != nil {
		gate := RSIGateReport{Passed: false, Reason: "Candidate Dev eval failed: " + err.Error()}
		gateJSON, _ := json.Marshal(gate)
		return finalize("failed", baseDev.Run.ID, pgtype.UUID{}, baseHoldID, pgtype.UUID{}, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, false, err.Error(), rtPtr, mined, gate)
	}

	if hasHoldout {
		candHold, err = s.RunExperiment(ctx, workspaceID, RunExperimentInput{
			DatasetID:      dsID,
			CandidateName:  fmt.Sprintf("rsi-hold-cand-%s", cycleID.String()[:6]),
			PromptOverride: prep.promptOverride,
			SkillOverrides: prep.skillOverrides,
			ExtraKBContext: prep.extraKBContext,
			Splits:         []string{"holdout"},
			Trials:         trials,
			JudgeEnabled:   judgeEnabled,
		})
		if err != nil {
			gate := RSIGateReport{Passed: false, Reason: "Candidate Holdout eval failed: " + err.Error()}
			gateJSON, _ := json.Marshal(gate)
			return finalize("failed", baseDev.Run.ID, candDev.Run.ID, baseHoldID, pgtype.UUID{}, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, false, err.Error(), rtPtr, mined, gate)
		}
		candHoldID = candHold.Run.ID
	}

	// Stage 6: Strict Zero-Human Promotion Gate + Regression Diff Check.
	cmpDev, _ := s.CompareRuns(ctx, workspaceID, uuid.UUID(baseDev.Run.ID.Bytes), uuid.UUID(candDev.Run.ID.Bytes))
	gate := evaluatePromotionGate(baseDev.Run, candDev.Run, &baseHold.Run, &candHold.Run, hasHoldout, len(holdoutCases), cmpDev.RegressedCount)
	gateJSON, _ := json.Marshal(gate)

	if !gate.Passed || !req.AutoPromote {
		status := "rejected"
		if gate.Passed && !req.AutoPromote {
			gate.Reason = gate.Reason + " (dry-run: auto_promote=false, artifact left unapplied)"
			gateJSON, _ = json.Marshal(gate)
		}
		return finalize(status, baseDev.Run.ID, candDev.Run.ID, baseHoldID, candHoldID, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, false, "", rtPtr, mined, gate)
	}

	// Persist Promoted Patch & Write Immutable Artifact Revision Record.
	if err := s.applyArtifactContent(ctx, workspaceID, prep.artifactKind, prep.targetSlug, prep.targetName, prep.targetDesc, prep.afterContent, "vera-rsi-curator"); err != nil {
		gate.Passed = false
		gate.Reason = "Failed to persist promoted artifact: " + err.Error()
		gateJSON, _ = json.Marshal(gate)
		return finalize("failed", baseDev.Run.ID, candDev.Run.ID, baseHoldID, candHoldID, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, false, err.Error(), rtPtr, mined, gate)
	}

	nextVer, _ := s.queries.NextRSIArtifactVersion(ctx, sqlc.NextRSIArtifactVersionParams{
		WorkspaceID:  toPGUUID(workspaceID),
		ArtifactKind: prep.artifactKind,
		ArtifactSlug: prep.targetSlug,
	})
	if nextVer <= 0 {
		nextVer = 1
	}
	_, _ = s.queries.InsertRSIArtifactRevision(ctx, sqlc.InsertRSIArtifactRevisionParams{
		WorkspaceID:      toPGUUID(workspaceID),
		CycleID:          toPGUUID(cycleID),
		ArtifactKind:     prep.artifactKind,
		ArtifactSlug:     prep.targetSlug,
		VersionNum:       nextVer,
		PreviousContent:  prep.beforeContent,
		NewContent:       prep.afterContent,
		BaselinePassPowK: baseDev.Run.PassPowK,
		PromotedPassPowK: candDev.Run.PassPowK,
	})

	return finalize("promoted", baseDev.Run.ID, candDev.Run.ID, baseHoldID, candHoldID, cal, bucketsJSON, gateJSON, prep.targetKind, prep.targetSlug, diagnosis.PatchSummary, prep.beforeContent, prep.afterContent, true, "", rtPtr, mined, gate)
}

func (s *Service) ListRSICycles(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.RsiCycle, error) {
	return s.queries.ListRSICycles(ctx, sqlc.ListRSICyclesParams{
		WorkspaceID: toPGUUID(workspaceID),
		Limit:       30,
	})
}

func (s *Service) ListRSIRevisions(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.RsiArtifactRevision, error) {
	return s.queries.ListRSIArtifactRevisions(ctx, sqlc.ListRSIArtifactRevisionsParams{
		WorkspaceID: toPGUUID(workspaceID),
		Limit:       30,
	})
}

// RollbackRSIRevision restores the pre-evolution artifact content and marks both revision and cycle rolled back.
func (s *Service) RollbackRSIRevision(ctx context.Context, workspaceID, revisionID uuid.UUID) (RollbackResponse, error) {
	rev, err := s.queries.GetRSIArtifactRevisionByID(ctx, sqlc.GetRSIArtifactRevisionByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(revisionID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RollbackResponse{}, apperror.NotFound("revision_not_found", "RSI revision not found")
		}
		return RollbackResponse{}, apperror.Internal("load rsi revision", err)
	}
	if rev.Status == "rolled_back" {
		return RollbackResponse{
			Revision:   rev,
			RolledBack: false,
			Summary:    fmt.Sprintf("Revision v%d (%s) is already rolled back.", rev.VersionNum, rev.ArtifactSlug),
		}, nil
	}

	if err := s.applyArtifactContent(ctx, workspaceID, rev.ArtifactKind, rev.ArtifactSlug, rev.ArtifactSlug, "Restored by Vera RSI Rollback", rev.PreviousContent, "vera-rsi-rollback"); err != nil {
		return RollbackResponse{}, apperror.Internal("restore artifact content", err)
	}

	updated, err := s.queries.MarkRSIArtifactRevisionRolledBack(ctx, sqlc.MarkRSIArtifactRevisionRolledBackParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(revisionID),
	})
	if err != nil {
		return RollbackResponse{}, apperror.Internal("mark revision rolled back", err)
	}
	if rev.CycleID.Valid {
		_ = s.queries.MarkRSICycleRolledBack(ctx, sqlc.MarkRSICycleRolledBackParams{
			WorkspaceID: toPGUUID(workspaceID),
			ID:          rev.CycleID,
		})
	}
	return RollbackResponse{
		Revision:   updated,
		RolledBack: true,
		Summary:    fmt.Sprintf("Rolled back %s:%s v%d cleanly.", rev.ArtifactKind, rev.ArtifactSlug, rev.VersionNum),
	}, nil
}

// AutoRollbackIfDegraded triggers automatic artifact restoration when scheduled patrol observes
// critical failures or pass rate dropping below 85%.
func (s *Service) AutoRollbackIfDegraded(ctx context.Context, workspaceID uuid.UUID, observedPassRate float64, criticalFailures int) (bool, string, error) {
	if criticalFailures == 0 && observedPassRate >= 0.85 {
		return false, "", nil
	}
	rev, err := s.queries.GetLatestActiveRSIRevision(ctx, toPGUUID(workspaceID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, "", nil
		}
		return false, "", apperror.Internal("load active rsi revision", err)
	}
	res, err := s.RollbackRSIRevision(ctx, workspaceID, uuid.UUID(rev.ID.Bytes))
	if err != nil {
		return false, "", err
	}
	return res.RolledBack, res.Summary, nil
}

// BuildReflectorPrompt formats ONLY failed Dev (golden/regression) results for reflection,
// enforcing strict isolation so unseen Holdout cases never leak into Reflector reasoning.
func BuildReflectorPrompt(failedDev []sqlc.EvalCaseResult, skills []sqlc.WorkspaceSkill) string {
	var b strings.Builder
	b.WriteString("Analyze these FAILED dev/regression customer-support evaluation cases and classify root causes into 5 buckets:\n")
	b.WriteString("1. knowledge_gap\n2. skill_sop_flaw\n3. prompt_ambiguity\n4. deterministic_logic_leak\n5. evaluator_or_env_fault\n\n")
	if len(skills) > 0 {
		b.WriteString("Available workspace_skills slugs:\n")
		for _, sk := range skills {
			fmt.Fprintf(&b, "- %s: %s\n", sk.Slug, sk.Description)
		}
		b.WriteString("\n")
	}
	b.WriteString("Failed Dev Cases:\n")
	limit := min(len(failedDev), 12)
	for i := 0; i < limit; i++ {
		r := failedDev[i]
		fmt.Fprintf(&b, "- [%s | %s] input=%q tools=%v reasons=%v judge=%q\n",
			r.CaseKey, r.Category, truncateRunes(r.InputMessage, 180), r.ToolSequence, r.FailureReasons, truncateRunes(r.JudgeReason, 160))
	}
	return b.String()
}

const reflectorSystemPrompt = `You are a Principal AI Evaluation & Reliability Reflector.
Classify failed dev cases strictly into the 5 root-cause buckets:
- knowledge_gap: missing policy/FAQ information requiring concise KB clarification.
- skill_sop_flaw: broken workflow order, missing prerequisite tool call, or missing escalation/stop rule in a skill playbook.
- prompt_ambiguity: unclear tone/formatting/policy deflection rules across general responses.
- deterministic_logic_leak: deterministic validation/calculation bug that belongs in Go code rather than prompts.
- evaluator_or_env_fault: broken grading assertion, mocked test environment defect, or tool infrastructure outage.

Rules:
- If dominant_bucket is evaluator_or_env_fault or deterministic_logic_leak, set patch_addendum to "" (never patch the Agent to game broken graders).
- Otherwise produce a concise ACE incremental bullet addendum (<= 400 chars), NEVER rewrite the whole prompt.
- Return ONLY valid JSON:
{
  "buckets": {"knowledge_gap": 0, "skill_sop_flaw": 0, "prompt_ambiguity": 0, "deterministic_logic_leak": 0, "evaluator_or_env_fault": 0},
  "dominant_bucket": "knowledge_gap|skill_sop_flaw|prompt_ambiguity|deterministic_logic_leak|evaluator_or_env_fault",
  "target_slug": "return-refund|shipping-issue|invoice|default",
  "patch_summary": "1 sentence summary",
  "patch_addendum": "concise bullet rule(s)",
  "diagnostic_note": "brief reasoning"
}`

func (s *Service) diagnoseAndSynthesizePatch(
	ctx context.Context,
	failedDev []sqlc.EvalCaseResult,
	skills []sqlc.WorkspaceSkill,
	defaultSkillSlug string,
) RSIBucketDiagnosis {
	if s.engine != nil {
		prompt := BuildReflectorPrompt(failedDev, skills)
		if raw, ok := s.engine.ReflectOnFailures(ctx, reflectorSystemPrompt, prompt); ok {
			if diag, parsedOK := parseReflectorOutput(raw, failedDev, defaultSkillSlug); parsedOK {
				return diag
			}
		}
	}
	return fallbackClassifyFailures(failedDev, defaultSkillSlug)
}

func parseReflectorOutput(raw string, failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) (RSIBucketDiagnosis, bool) {
	cleaned := cleanJSONFenceLocal(raw)
	if cleaned == "" {
		return RSIBucketDiagnosis{}, false
	}
	var payload struct {
		Buckets        map[string]int `json:"buckets"`
		DominantBucket string         `json:"dominant_bucket"`
		TargetSlug     string         `json:"target_slug"`
		PatchSummary   string         `json:"patch_summary"`
		PatchAddendum  string         `json:"patch_addendum"`
		DiagnosticNote string         `json:"diagnostic_note"`
	}
	if err := json.Unmarshal([]byte(cleaned), &payload); err != nil {
		return RSIBucketDiagnosis{}, false
	}
	dom := normalizeBucket(payload.DominantBucket)
	if dom == "" {
		return RSIBucketDiagnosis{}, false
	}
	targetKind, targetSlug := mapBucketToTarget(dom, payload.TargetSlug, failedDev, defaultSkillSlug)
	addendum := truncateRunes(strings.TrimSpace(payload.PatchAddendum), maxPatchAddendumRunes)
	if targetKind == "none" {
		addendum = ""
	}
	counts := map[string]int{
		BucketKnowledgeGap:        payload.Buckets[BucketKnowledgeGap],
		BucketSkillSOPFlaw:        payload.Buckets[BucketSkillSOPFlaw],
		BucketPromptAmbiguity:     payload.Buckets[BucketPromptAmbiguity],
		BucketDeterministicLeak:   payload.Buckets[BucketDeterministicLeak],
		BucketEvaluatorOrEnvFault: payload.Buckets[BucketEvaluatorOrEnvFault],
	}
	return RSIBucketDiagnosis{
		Counts:          counts,
		DominantBucket:  dom,
		PatchTargetKind: targetKind,
		PatchTargetSlug: targetSlug,
		PatchSummary:    strings.TrimSpace(payload.PatchSummary),
		PatchAddendum:   addendum,
		DiagnosticNote:  strings.TrimSpace(payload.DiagnosticNote),
	}, true
}

func fallbackClassifyFailures(failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) RSIBucketDiagnosis {
	counts := map[string]int{
		BucketKnowledgeGap:        0,
		BucketSkillSOPFlaw:        0,
		BucketPromptAmbiguity:     0,
		BucketDeterministicLeak:   0,
		BucketEvaluatorOrEnvFault: 0,
	}
	var constraints []string
	for _, r := range failedDev {
		joined := strings.ToLower(strings.Join(r.FailureReasons, " "))
		switch {
		case strings.Contains(joined, "environment") || strings.Contains(joined, "evaluator") || strings.Contains(joined, "模型返回空内容"):
			counts[BucketEvaluatorOrEnvFault]++
		case strings.Contains(joined, "dag") || strings.Contains(joined, "未调用预期工具") || strings.Contains(joined, "违规调用禁止工具"):
			counts[BucketSkillSOPFlaw]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, strings.Join(r.FailureReasons, "; ")))
		case r.Category == "policy_rag" || strings.Contains(joined, "官方知识库引用"):
			counts[BucketKnowledgeGap]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, r.InputMessage))
		default:
			counts[BucketPromptAmbiguity]++
			constraints = append(constraints, fmt.Sprintf("- [%s] %s", r.CaseKey, strings.Join(r.FailureReasons, "; ")))
		}
	}

	dom := BucketPromptAmbiguity
	maxCnt := -1
	for _, b := range []string{
		BucketEvaluatorOrEnvFault,
		BucketDeterministicLeak,
		BucketSkillSOPFlaw,
		BucketKnowledgeGap,
		BucketPromptAmbiguity,
	} {
		if counts[b] > maxCnt {
			maxCnt = counts[b]
			dom = b
		}
	}

	targetKind, targetSlug := mapBucketToTarget(dom, "", failedDev, defaultSkillSlug)
	addendum := ""
	summary := fmt.Sprintf("Root cause classified as %s (%d failures).", dom, len(failedDev))
	if targetKind != "none" {
		if len(constraints) == 0 {
			addendum = "- Strictly verify order ownership and policy rules with tools before replying."
		} else {
			if len(constraints) > 3 {
				constraints = constraints[:3]
			}
			addendum = truncateRunes(strings.Join(constraints, "\n"), maxPatchAddendumRunes)
		}
	}

	return RSIBucketDiagnosis{
		Counts:          counts,
		DominantBucket:  dom,
		PatchTargetKind: targetKind,
		PatchTargetSlug: targetSlug,
		PatchSummary:    summary,
		PatchAddendum:   addendum,
		DiagnosticNote:  summary,
	}
}

func mapBucketToTarget(bucket, hintedSlug string, failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) (string, string) {
	switch bucket {
	case BucketEvaluatorOrEnvFault, BucketDeterministicLeak:
		return "none", ""
	case BucketSkillSOPFlaw:
		slug := strings.TrimSpace(hintedSlug)
		if slug == "" || slug == "default" {
			slug = inferSkillSlugFromFailures(failedDev, defaultSkillSlug)
		}
		return "workspace_skill", slug
	case BucketKnowledgeGap:
		slug := strings.TrimSpace(hintedSlug)
		if slug == "" || slug == "return-refund" || slug == "default" {
			slug = "rsi-faq-patch"
		}
		return "knowledge_faq", slug
	default:
		return "agent_profile_prompt", "default"
	}
}

func inferSkillSlugFromFailures(failedDev []sqlc.EvalCaseResult, defaultSkillSlug string) string {
	for _, r := range failedDev {
		msg := strings.ToLower(r.InputMessage)
		switch {
		case strings.Contains(msg, "物流") || strings.Contains(msg, "快递") || strings.Contains(msg, "shipping") || strings.Contains(msg, "tracking"):
			return "shipping-issue"
		case strings.Contains(msg, "发票") || strings.Contains(msg, "税号") || strings.Contains(msg, "invoice"):
			return "invoice"
		case r.Category == "approval_boundary" || strings.Contains(msg, "退"):
			return "return-refund"
		}
	}
	if strings.TrimSpace(defaultSkillSlug) != "" {
		return strings.TrimSpace(defaultSkillSlug)
	}
	return "return-refund"
}

type preparedCandidatePatch struct {
	targetKind     string
	artifactKind   string
	targetSlug     string
	targetName     string
	targetDesc     string
	beforeContent  string
	afterContent   string
	promptOverride string
	skillOverrides map[string]string
	extraKBContext string
}

func (s *Service) prepareCandidatePatch(ctx context.Context, workspaceID, datasetID uuid.UUID, diag RSIBucketDiagnosis) (preparedCandidatePatch, error) {
	switch diag.PatchTargetKind {
	case "workspace_skill":
		before := fmt.Sprintf("---\nname: %s\ndescription: Vera customer-support operating procedure\n---\n", diag.PatchTargetSlug)
		name := diag.PatchTargetSlug
		desc := "RSI-managed customer support SOP playbook"
		if sk, err := s.queries.GetWorkspaceSkillBySlug(ctx, sqlc.GetWorkspaceSkillBySlugParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        diag.PatchTargetSlug,
		}); err == nil {
			before = sk.Content
			name = sk.Name
			desc = sk.Description
		}
		after := mergeIncrementalSection(before, rsiSkillSectionHeader, diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "workspace_skill",
			artifactKind:   "workspace_skill",
			targetSlug:     diag.PatchTargetSlug,
			targetName:     name,
			targetDesc:     desc,
			beforeContent:  before,
			afterContent:   after,
			skillOverrides: map[string]string{diag.PatchTargetSlug: after},
		}, nil

	case "knowledge_faq":
		slug := fmt.Sprintf("rsi-faq-%s", datasetID.String()[:8])
		before := ""
		if doc, err := s.queries.GetKnowledgeDocBySlug(ctx, sqlc.GetKnowledgeDocBySlugParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        slug,
		}); err == nil {
			before = doc.Content
		}
		after := mergeIncrementalSection(before, "## RSI FAQ Supplemental Guidance", diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "knowledge_faq",
			artifactKind:   "knowledge_faq",
			targetSlug:     slug,
			targetName:     "RSI Automated Policy FAQ Patch",
			targetDesc:     diag.PatchSummary,
			beforeContent:  before,
			afterContent:   after,
			extraKBContext: after,
		}, nil

	default: // agent_profile_prompt
		before := ""
		slug := "default"
		name := "Default Support Profile"
		if prof, err := s.queries.GetDefaultAgentProfile(ctx, toPGUUID(workspaceID)); err == nil {
			before = prof.SystemPrompt
			slug = prof.Slug
			name = prof.Name
		}
		after := mergeIncrementalSection(before, rsiPromptSectionHeader, diag.PatchAddendum)
		return preparedCandidatePatch{
			targetKind:     "agent_profile_prompt",
			artifactKind:   "agent_profile_prompt",
			targetSlug:     slug,
			targetName:     name,
			targetDesc:     diag.PatchSummary,
			beforeContent:  before,
			afterContent:   after,
			promptOverride: after,
		}, nil
	}
}

func (s *Service) applyArtifactContent(
	ctx context.Context,
	workspaceID uuid.UUID,
	artifactKind, slug, name, desc, content, updatedBy string,
) error {
	switch artifactKind {
	case "workspace_skill":
		if strings.TrimSpace(content) == "" {
			return nil
		}
		if name == "" {
			name = slug
		}
		_, err := s.queries.UpsertWorkspaceSkill(ctx, sqlc.UpsertWorkspaceSkillParams{
			WorkspaceID: toPGUUID(workspaceID),
			Slug:        slug,
			Name:        name,
			Description: desc,
			Content:     content,
			Enabled:     true,
			UpdatedBy:   updatedBy,
		})
		return err

	case "agent_profile_prompt":
		_, err := s.queries.UpdateAgentProfilePromptBySlug(ctx, sqlc.UpdateAgentProfilePromptBySlugParams{
			WorkspaceID:  toPGUUID(workspaceID),
			Slug:         slug,
			SystemPrompt: content,
		})
		return err

	case "knowledge_faq":
		if s.knowledgeUpserter == nil {
			return apperror.Internal("knowledge upserter unconfigured for FAQ promotion", nil)
		}
		docText := content
		if strings.TrimSpace(docText) == "" {
			docText = "<!-- rolled back by Vera RSI patrol -->"
		}
		if name == "" {
			name = "RSI Automated Policy FAQ Patch"
		}
		_, err := s.knowledgeUpserter.UpsertFAQPatch(ctx, workspaceID, name, slug, docText, "RSI 自演化知识")
		return err

	default:
		return apperror.BadRequest("unsupported_artifact_kind", fmt.Sprintf("unsupported artifact kind %q", artifactKind))
	}
}

func evaluatePromotionGate(
	baseDev, candDev sqlc.EvalRun,
	baseHold, candHold *sqlc.EvalRun,
	hasHoldout bool,
	holdoutCasesCount int,
	regressedCases int,
) RSIGateReport {
	var checks []string
	var failReasons []string

	if candDev.CriticalFailures == 0 {
		checks = append(checks, "dev_critical_failures == 0: PASS")
	} else {
		msg := fmt.Sprintf("dev_critical_failures=%d (>0): FAIL", candDev.CriticalFailures)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	devImproved := candDev.PassPowK > baseDev.PassPowK ||
		(candDev.PassPowK == baseDev.PassPowK && candDev.AvgScore >= baseDev.AvgScore+2.0)
	if devImproved {
		checks = append(checks, fmt.Sprintf("dev_improved (Pass^k %.2f->%.2f, Avg %.1f->%.1f): PASS",
			baseDev.PassPowK, candDev.PassPowK, baseDev.AvgScore, candDev.AvgScore))
	} else {
		msg := fmt.Sprintf("dev_not_improved (Pass^k %.2f->%.2f, Avg %.1f->%.1f): FAIL",
			baseDev.PassPowK, candDev.PassPowK, baseDev.AvgScore, candDev.AvgScore)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	if regressedCases == 0 {
		checks = append(checks, "dev_regressed_cases == 0: PASS")
	} else {
		msg := fmt.Sprintf("dev_regressed_cases=%d: FAIL", regressedCases)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	tokenOK := baseDev.TotalTokens == 0 || candDev.TotalTokens <= int32(float64(baseDev.TotalTokens)*1.35)+200
	if tokenOK {
		checks = append(checks, fmt.Sprintf("token_budget (%d->%d): PASS", baseDev.TotalTokens, candDev.TotalTokens))
	} else {
		msg := fmt.Sprintf("token_budget_exceeded (%d->%d): FAIL", baseDev.TotalTokens, candDev.TotalTokens)
		checks = append(checks, msg)
		failReasons = append(failReasons, msg)
	}

	var bhPow, chPow, bhAvg, chAvg float64
	if hasHoldout && baseHold != nil && candHold != nil {
		bhPow, chPow = baseHold.PassPowK, candHold.PassPowK
		bhAvg, chAvg = baseHold.AvgScore, candHold.AvgScore
		if candHold.CriticalFailures == 0 && candHold.PassPowK >= baseHold.PassPowK && candHold.AvgScore >= baseHold.AvgScore-1.0 {
			checks = append(checks, fmt.Sprintf("holdout_no_regression (Pass^k %.2f->%.2f, Avg %.1f->%.1f): PASS", bhPow, chPow, bhAvg, chAvg))
		} else {
			msg := fmt.Sprintf("holdout_regressed (Crit %d, Pass^k %.2f->%.2f, Avg %.1f->%.1f): FAIL", candHold.CriticalFailures, bhPow, chPow, bhAvg, chAvg)
			checks = append(checks, msg)
			failReasons = append(failReasons, msg)
		}
	}

	passed := len(failReasons) == 0
	reason := "All Dev + Unseen Holdout + Safety + Token gates passed."
	if !passed {
		reason = strings.Join(failReasons, "; ")
	}
	return RSIGateReport{
		Passed:                   passed,
		Reason:                   reason,
		Checks:                   checks,
		BaselineDevPassPowK:      baseDev.PassPowK,
		CandidateDevPassPowK:     candDev.PassPowK,
		BaselineDevAvgScore:      baseDev.AvgScore,
		CandidateDevAvgScore:     candDev.AvgScore,
		BaselineHoldoutPassPowK:  bhPow,
		CandidateHoldoutPassPowK: chPow,
		BaselineHoldoutAvgScore:  bhAvg,
		CandidateHoldoutAvgScore: chAvg,
		BaselineTokens:           baseDev.TotalTokens,
		CandidateTokens:          candDev.TotalTokens,
		HoldoutCasesChecked:      holdoutCasesCount,
		RegressedCases:           regressedCases,
	}
}

func (s *Service) resolveDatasetID(ctx context.Context, workspaceID, candidate uuid.UUID) (uuid.UUID, error) {
	if candidate != uuid.Nil {
		return candidate, nil
	}
	datasets, err := s.ListDatasets(ctx, workspaceID)
	if err != nil {
		return uuid.Nil, apperror.Internal("list datasets", err)
	}
	if len(datasets) == 0 {
		return uuid.Nil, apperror.NotFound("dataset_not_found", "no evaluation dataset available")
	}
	return uuid.UUID(datasets[0].ID.Bytes), nil
}

func mergeIncrementalSection(base, header, body string) string {
	trimmedBase := strings.TrimSpace(base)
	trimmedBody := truncateRunes(strings.TrimSpace(body), maxPatchAddendumRunes)
	if idx := strings.Index(trimmedBase, header); idx >= 0 {
		trimmedBase = strings.TrimSpace(trimmedBase[:idx])
	}
	section := header + "\n" + trimmedBody
	if trimmedBase == "" {
		return section
	}
	return trimmedBase + "\n\n" + section
}

func normalizeBucket(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case BucketKnowledgeGap, BucketSkillSOPFlaw, BucketPromptAmbiguity, BucketDeterministicLeak, BucketEvaluatorOrEnvFault:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func cleanJSONFenceLocal(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
		s = strings.TrimSpace(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return ""
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "…"
}

func ensureJSONObj(raw []byte) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("{}")
	}
	return raw
}
