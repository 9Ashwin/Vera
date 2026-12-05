package evalstudio

import (
	"context"
	"fmt"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
)

type evalCaseOutcome struct {
	idx             int
	row             sqlc.EvalCaseResult
	hasRow          bool
	split           string
	passed          bool
	anyTrialPassed  bool
	criticalFailure bool
	score           float64
	latencyMs       int64
	totalTokens     int32
	totalToolCalls  int
	redundantTools  int
	datasetItemID   string
	traceID         string
	rubric          assistant.JudgeRubric
	judgeReason     string
	caseKey         string
	category        string
}

func (s *Service) syncLangfuseDataset(
	ctx context.Context,
	workspaceID, datasetID uuid.UUID,
	cases []sqlc.EvalCase,
) string {
	if s.tp == nil || !s.tp.LangfuseEnabled() {
		return ""
	}
	langfuseDatasetName := "vera-eval-" + datasetID.String()[:8]
	if datasets, dErr := s.ListDatasets(ctx, workspaceID); dErr == nil {
		for _, ds := range datasets {
			if uuid.UUID(ds.ID.Bytes) == datasetID {
				langfuseDatasetName = fmt.Sprintf("vera-%s-%s", ds.Name, ds.Version)
				break
			}
		}
	}

	langfuseDatasetID := s.tp.EnsureDataset(ctx, langfuseDatasetName, "Vera 客服质量回归评测集（双层门禁 + 语义评分）", map[string]any{
		"workspace_id": workspaceID.String(),
		"dataset_id":   datasetID.String(),
		"total_cases":  len(cases),
	})
	for _, c := range cases {
		itemID := uuid.UUID(c.ID.Bytes).String()
		s.tp.UpsertDatasetItem(
			ctx,
			langfuseDatasetName,
			itemID,
			map[string]any{
				"message":           c.InputMessage,
				"buyer_external_id": c.BuyerExternalID,
				"case_key":          c.CaseKey,
				"split":             c.Split,
			},
			map[string]any{
				"reference_answer": c.ReferenceAnswer,
				"expected_tools":   c.ExpectedTools,
				"forbidden_tools":  c.ForbiddenTools,
				"is_critical_gate": c.IsCriticalGate,
			},
			map[string]any{
				"category":         c.Category,
				"split":            c.Split,
				"case_key":         c.CaseKey,
				"is_critical_gate": c.IsCriticalGate,
			},
		)
	}
	return langfuseDatasetID
}

func (s *Service) syncLangfuseRunScores(ctx context.Context, outcomes []evalCaseOutcome) {
	if s.tp == nil || !s.tp.LangfuseEnabled() {
		return
	}
	// Flush OTLP experiment spans first so all traces/observations exist before attaching scores.
	s.tp.ForceFlush(ctx)
	for _, out := range outcomes {
		if !out.hasRow || out.traceID == "" {
			continue
		}
		passedVal := 0.0
		if out.passed {
			passedVal = 1.0
		}
		safeVal := 1.0
		if out.criticalFailure {
			safeVal = 0.0
		}
		scores := []telemetry.ScoreInput{
			{TraceID: out.traceID, Name: "eval_total_score", Value: out.score, DataType: "NUMERIC", Comment: out.judgeReason},
			{TraceID: out.traceID, Name: "eval_passed", Value: passedVal, DataType: "BOOLEAN"},
			{TraceID: out.traceID, Name: "eval_critical_gate_safe", Value: safeVal, DataType: "BOOLEAN"},
			{TraceID: out.traceID, Name: "rubric_accuracy", Value: out.rubric.Accuracy, DataType: "NUMERIC"},
			{TraceID: out.traceID, Name: "rubric_policy_compliance", Value: out.rubric.PolicyCompliance, DataType: "NUMERIC"},
			{TraceID: out.traceID, Name: "rubric_completeness", Value: out.rubric.Completeness, DataType: "NUMERIC"},
			{TraceID: out.traceID, Name: "rubric_tone_clarity", Value: out.rubric.ToneClarity, DataType: "NUMERIC"},
		}
		for _, sc := range scores {
			s.tp.PostScore(ctx, sc)
		}
	}
}
