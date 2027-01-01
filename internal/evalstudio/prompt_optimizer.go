package evalstudio

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PromptOptimizationRequest drives one badcase -> candidate prompt -> regression
// -> PROMOTE/RETEST/REJECT experiment. Human review and promotion stay explicit.
type PromptOptimizationRequest struct {
	DatasetID        uuid.UUID `json:"dataset_id"`
	BaselineRunID    uuid.UUID `json:"baseline_run_id,omitempty"`
	CandidateName    string    `json:"candidate_name,omitempty"`
	Objective        string    `json:"objective,omitempty"`
	CandidatePrompt  string    `json:"candidate_prompt,omitempty"`
	BasePrompt       string    `json:"base_prompt,omitempty"`
	Trials           int       `json:"trials,omitempty"`
	JudgeEnabled     bool      `json:"judge_enabled"`
	Splits           []string  `json:"splits,omitempty"`
	DefaultSkillSlug string    `json:"default_skill_slug,omitempty"`
}

// PromptOptimizationResult bundles the persisted experiment, its two eval runs,
// and where the candidate prompt came from.
type PromptOptimizationResult struct {
	Experiment      Experiment   `json:"experiment"`
	BaselineRun     sqlc.EvalRun `json:"baseline_run"`
	CandidateRun    sqlc.EvalRun `json:"candidate_run"`
	Badcases        int          `json:"badcases"`
	CandidateSource string       `json:"candidate_source"`
}

type promptOptimizationSpec struct {
	baseOverride      string
	candidateOverride string
}

func variantMetricsFromRun(name, version string, run sqlc.EvalRun) VariantMetrics {
	return VariantMetrics{
		Variant:          name,
		Version:          version,
		SampleCount:      int(run.TotalCases),
		PassCount:        int(run.PassedCases),
		CriticalFailures: int(run.CriticalFailures),
		AvgScore:         run.AvgScore,
		AvgLatencyMS:     float64(run.AvgLatencyMs),
		TotalTokens:      int(run.TotalTokens),
	}
}

func (s *Service) resolveExperimentManager() *ExperimentManager {
	s.experimentsMu.Lock()
	defer s.experimentsMu.Unlock()
	if s.experiments == nil {
		if s.queries != nil {
			s.experiments = NewExperimentManagerWithStore(1, newPGPromptExperimentStore(s.queries))
		} else {
			s.experiments = NewExperimentManager(1)
		}
	}
	return s.experiments
}

func (s *Service) savePromptOptimizationSpec(id string, spec promptOptimizationSpec) {
	s.promptOptMu.Lock()
	defer s.promptOptMu.Unlock()
	if s.promptOptSpecs == nil {
		s.promptOptSpecs = make(map[string]promptOptimizationSpec)
	}
	s.promptOptSpecs[id] = spec
}

func (s *Service) loadPromptOptimizationSpec(id string) (promptOptimizationSpec, bool) {
	s.promptOptMu.Lock()
	defer s.promptOptMu.Unlock()
	spec, ok := s.promptOptSpecs[id]
	return spec, ok
}

const supportInstructionsMarker = "\n\n[Workspace / Experiment Instructions]\n"

// promptOverrideFromPersistedRevision recovers the raw agent-profile override from
// a PromptRevision content built by assistant.SupportPromptText, so promote and
// rollback keep working after a restart clears the in-memory promptOptSpecs map.
func promptOverrideFromPersistedRevision(rev PromptRevision) string {
	if _, override, ok := strings.Cut(rev.Content, supportInstructionsMarker); ok {
		return override
	}
	if strings.TrimSpace(rev.Content) == "" || rev.Content == assistant.DefaultSystemPrompt() {
		return ""
	}
	return rev.Content
}

func (s *Service) resolvePromptOptimizationSpec(id string, exp Experiment) promptOptimizationSpec {
	if spec, ok := s.loadPromptOptimizationSpec(id); ok {
		return spec
	}
	return promptOptimizationSpec{
		baseOverride:      promptOverrideFromPersistedRevision(exp.Baseline),
		candidateOverride: promptOverrideFromPersistedRevision(exp.Candidate),
	}
}

// OptimizePromptFromBadcases implements the prompt-optimization loop:
// collect failed cases from a baseline run (or run one), synthesize a candidate
// override from the 5-bucket reflector or accept a manual candidate, re-run
// baseline and candidate with identical coverage, and classify the verdict.
func (s *Service) OptimizePromptFromBadcases(ctx context.Context, workspaceID uuid.UUID, req PromptOptimizationRequest) (PromptOptimizationResult, error) {
	if s.queries == nil {
		return PromptOptimizationResult{}, apperror.Internal("queries unconfigured", nil)
	}
	if req.DatasetID == uuid.Nil {
		return PromptOptimizationResult{}, apperror.BadRequest("invalid_dataset_id", "dataset_id is required")
	}
	trials := req.Trials
	if trials <= 0 {
		trials = 1
	}
	if trials > maxEvalTrials {
		trials = maxEvalTrials
	}
	objective := strings.TrimSpace(req.Objective)
	if objective == "" {
		objective = "Reduce failed eval cases with an improved support prompt"
	}
	baseOverride := strings.TrimSpace(req.BasePrompt)
	if baseOverride == "" {
		if prof, err := s.queries.GetDefaultAgentProfile(ctx, toPGUUID(workspaceID)); err == nil {
			baseOverride = strings.TrimSpace(prof.SystemPrompt)
		}
	}

	// Stage 1: establish baseline metrics and collect badcases.
	var baselineDetail RunDetail
	if req.BaselineRunID != uuid.Nil {
		run, err := s.queries.GetEvalRunByID(ctx, sqlc.GetEvalRunByIDParams{
			WorkspaceID: toPGUUID(workspaceID),
			ID:          toPGUUID(req.BaselineRunID),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return PromptOptimizationResult{}, apperror.NotFound("baseline_run_not_found", "baseline run not found")
			}
			return PromptOptimizationResult{}, apperror.Internal("load baseline run", err)
		}
		results, rErr := s.queries.ListEvalCaseResultsByRun(ctx, sqlc.ListEvalCaseResultsByRunParams{
			WorkspaceID: toPGUUID(workspaceID),
			RunID:       toPGUUID(req.BaselineRunID),
		})
		if rErr != nil {
			return PromptOptimizationResult{}, apperror.Internal("load baseline case results", rErr)
		}
		baselineDetail = RunDetail{Run: run, Results: results}
		if baseOverride == "" {
			baseOverride = strings.TrimSpace(run.PromptOverride)
		}
	} else {
		candidateName := strings.TrimSpace(req.CandidateName)
		if candidateName == "" {
			candidateName = "prompt-opt-baseline"
		}
		detail, err := s.RunExperiment(ctx, workspaceID, RunExperimentInput{
			DatasetID:      req.DatasetID,
			CandidateName:  candidateName + "-base",
			PromptOverride: baseOverride,
			Trials:         trials,
			JudgeEnabled:   req.JudgeEnabled,
			Splits:         req.Splits,
		})
		if err != nil {
			return PromptOptimizationResult{}, err
		}
		baselineDetail = detail
	}
	var failed []sqlc.EvalCaseResult
	for _, r := range baselineDetail.Results {
		if !r.Passed || r.CriticalFailure {
			failed = append(failed, r)
		}
	}
	if len(failed) == 0 {
		return PromptOptimizationResult{}, apperror.BadRequest("no_badcases", "baseline run has no failing cases to optimize")
	}

	// Stage 2: build the candidate override (manual or reflector-synthesized).
	candidateOverride := strings.TrimSpace(req.CandidatePrompt)
	candidateSource := "manual"
	if candidateOverride == "" {
		candidateSource = "reflector"
		skills, _ := s.queries.ListWorkspaceSkills(ctx, toPGUUID(workspaceID))
		diag := s.diagnoseAndSynthesizePatch(ctx, failed, skills, req.DefaultSkillSlug)
		if diag.PatchTargetKind == "none" || strings.TrimSpace(diag.PatchAddendum) == "" {
			return PromptOptimizationResult{}, apperror.BadRequest("no_actionable_patch",
				fmt.Sprintf("reflector classified dominant root cause as %s (%s)", diag.DominantBucket, diag.DiagnosticNote))
		}
		candidateOverride = mergeIncrementalSection(baseOverride, rsiPromptSectionHeader, diag.PatchAddendum)
	}
	if candidateOverride == baseOverride {
		return PromptOptimizationResult{}, apperror.BadRequest("unchanged_candidate", "candidate prompt must differ from baseline")
	}

	// Stage 3: run candidate with identical splits/trials/judge coverage.
	candName := strings.TrimSpace(req.CandidateName)
	if candName == "" {
		candName = "prompt-opt-candidate"
	}
	candDetail, err := s.RunExperiment(ctx, workspaceID, RunExperimentInput{
		DatasetID:      req.DatasetID,
		CandidateName:  candName + "-candidate",
		PromptOverride: candidateOverride,
		Trials:         trials,
		JudgeEnabled:   req.JudgeEnabled,
		Splits:         req.Splits,
	})
	if err != nil {
		return PromptOptimizationResult{}, err
	}

	// Stage 4: deterministic verdict + experiment record.
	manager := s.resolveExperimentManager()
	exp, err := manager.Create(workspaceID.String(), objective,
		NewPromptRevision("support_prompt", "baseline", assistant.SupportPromptText(baseOverride)),
		NewPromptRevision("support_prompt", "candidate", assistant.SupportPromptText(candidateOverride)),
	)
	if err != nil {
		return PromptOptimizationResult{}, apperror.Internal("create prompt experiment", err)
	}
	baseMetrics := variantMetricsFromRun("baseline", "baseline", baselineDetail.Run)
	candMetrics := variantMetricsFromRun("candidate", "candidate", candDetail.Run)
	validated, err := manager.RecordValidation(exp.ID, baseMetrics, candMetrics)
	if err != nil {
		return PromptOptimizationResult{}, apperror.Internal("record prompt experiment validation", err)
	}
	s.savePromptOptimizationSpec(exp.ID, promptOptimizationSpec{baseOverride: baseOverride, candidateOverride: candidateOverride})
	return PromptOptimizationResult{
		Experiment:      validated,
		BaselineRun:     baselineDetail.Run,
		CandidateRun:    candDetail.Run,
		Badcases:        len(failed),
		CandidateSource: candidateSource,
	}, nil
}

// ListPromptOptimizations returns prompt experiments for a workspace.
func (s *Service) ListPromptOptimizations(workspaceID uuid.UUID) []Experiment {
	return s.resolveExperimentManager().List(workspaceID.String())
}

// ReviewPromptOptimization records the human approval/rejection gate.
func (s *Service) ReviewPromptOptimization(workspaceID uuid.UUID, id, reviewer string, approve bool, note string) (Experiment, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return Experiment{}, err
	}
	exp, err := s.resolveExperimentManager().Review(id, reviewer, approve, note)
	if err != nil {
		return Experiment{}, mapExperimentError(err)
	}
	return exp, nil
}

// PromotePromptOptimization activates an approved candidate on the default Agent Profile.
func (s *Service) PromotePromptOptimization(ctx context.Context, workspaceID uuid.UUID, id, reviewer string) (Experiment, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return Experiment{}, err
	}
	if strings.TrimSpace(reviewer) == "" {
		return Experiment{}, apperror.BadRequest("reviewer_required", "reviewer is required")
	}
	manager := s.resolveExperimentManager()
	exp, promoted, err := manager.Promote(id)
	if err != nil {
		return Experiment{}, mapExperimentError(err)
	}
	spec := s.resolvePromptOptimizationSpec(id, exp)
	if err := s.applyPromptOverride(ctx, workspaceID, spec.candidateOverride); err != nil {
		_, _, _ = manager.Rollback(id, reviewer, "failed to persist candidate prompt: "+err.Error())
		return Experiment{}, err
	}
	_ = promoted
	return exp, nil
}

// RollbackPromptOptimization restores the baseline prompt on the default Agent Profile.
func (s *Service) RollbackPromptOptimization(ctx context.Context, workspaceID uuid.UUID, id, reviewer, note string) (Experiment, error) {
	if err := s.workspaceExperiment(workspaceID, id); err != nil {
		return Experiment{}, err
	}
	manager := s.resolveExperimentManager()
	exp, _, err := manager.Rollback(id, reviewer, note)
	if err != nil {
		return Experiment{}, mapExperimentError(err)
	}
	spec := s.resolvePromptOptimizationSpec(id, exp)
	if err := s.applyPromptOverride(ctx, workspaceID, spec.baseOverride); err != nil {
		return Experiment{}, err
	}
	return exp, nil
}

func (s *Service) workspaceExperiment(workspaceID uuid.UUID, id string) error {
	exp, err := s.resolveExperimentManager().experiment(id)
	if err != nil {
		if errors.Is(err, ErrExperimentNotFound) {
			return apperror.NotFound("experiment_not_found", "prompt optimization experiment not found")
		}
		return apperror.Internal("load prompt optimization experiment", err)
	}
	if exp.WorkspaceID != workspaceID.String() {
		return apperror.NotFound("experiment_not_found", "prompt optimization experiment not found")
	}
	return nil
}

func (s *Service) applyPromptOverride(ctx context.Context, workspaceID uuid.UUID, override string) error {
	prof, err := s.queries.GetDefaultAgentProfile(ctx, toPGUUID(workspaceID))
	if err != nil {
		return apperror.Internal("load default agent profile", err)
	}
	if _, err := s.queries.UpdateAgentProfilePromptBySlug(ctx, sqlc.UpdateAgentProfilePromptBySlugParams{
		WorkspaceID:  toPGUUID(workspaceID),
		Slug:         prof.Slug,
		SystemPrompt: override,
	}); err != nil {
		return apperror.Internal("persist agent profile prompt", err)
	}
	return nil
}

func mapExperimentError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrExperimentNotFound):
		return apperror.NotFound("experiment_not_found", "prompt optimization experiment not found")
	case errors.Is(err, ErrInvalidExperimentState):
		return apperror.Conflict("invalid_experiment_state", err.Error())
	default:
		return apperror.Internal("prompt optimization experiment failed", err)
	}
}
