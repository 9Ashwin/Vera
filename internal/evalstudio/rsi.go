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
