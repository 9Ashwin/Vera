package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunExperiment executes every case in datasetID through the real Assistant Engine and grades with Hard Gate + Rubric.
func (s *Service) RunExperiment(ctx context.Context, workspaceID uuid.UUID, in RunExperimentInput) (RunDetail, error) {
	in.CandidateName = strings.TrimSpace(in.CandidateName)
	if in.CandidateName == "" {
		in.CandidateName = "candidate-" + time.Now().Format("150405")
	}
	if in.ModelSlot == "" {
		in.ModelSlot = "primary"
	}

	cases, err := s.ListCases(ctx, workspaceID, in.DatasetID)
	if err != nil {
		return RunDetail{}, apperror.Internal("list eval cases", err)
	}
	if len(cases) == 0 {
		return RunDetail{}, apperror.BadRequest("empty_dataset", "evaluation dataset has no cases")
	}

	var createdBy pgtype.UUID
	if in.CreatedBy != nil {
		createdBy = toPGUUID(*in.CreatedBy)
	}
	runRec, err := s.queries.CreateEvalRun(ctx, sqlc.CreateEvalRunParams{
		WorkspaceID:    toPGUUID(workspaceID),
		DatasetID:      toPGUUID(in.DatasetID),
		CandidateName:  in.CandidateName,
		ModelSlot:      in.ModelSlot,
		ModelName:      in.ModelSlot,
		PromptOverride: strings.TrimSpace(in.PromptOverride),
		JudgeEnabled:   in.JudgeEnabled,
		TotalCases:     int32(len(cases)),
		CreatedBy:      createdBy,
	})
	if err != nil {
		return RunDetail{}, apperror.Internal("create eval run", err)
	}
	runID := uuid.UUID(runRec.ID.Bytes)

	// Ensure a dedicated isolated eval visitor exists so eval runs do not pollute real customer history.
	evalVisitor, err := s.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: toPGUUID(workspaceID),
		ExternalID:  "eval-harness-runner",
		DisplayName: "Eval Harness Runner",
		Metadata:    json.RawMessage(`{"kind":"eval_runner"}`),
	})
	if err != nil {
		return RunDetail{}, apperror.Internal("upsert eval visitor", err)
	}
	evalVisitorID := uuid.UUID(evalVisitor.ID.Bytes)

	// Sync Dataset & Items to Langfuse Cloud when enabled.
	langfuseDatasetName := "vera-eval-" + in.DatasetID.String()[:8]
	if datasets, dErr := s.ListDatasets(ctx, workspaceID); dErr == nil {
		for _, ds := range datasets {
			if uuid.UUID(ds.ID.Bytes) == in.DatasetID {
				langfuseDatasetName = fmt.Sprintf("vera-%s-%s", ds.Name, ds.Version)
				break
			}
		}
	}
	if s.tp != nil && s.tp.LangfuseEnabled() {
		s.tp.EnsureDataset(ctx, langfuseDatasetName, "Vera 客服质量回归评测集（双层门禁 + 语义评分）", map[string]any{
			"workspace_id": workspaceID.String(),
			"dataset_id":   in.DatasetID.String(),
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
				},
				map[string]any{
					"reference_answer": c.ReferenceAnswer,
					"expected_tools":   c.ExpectedTools,
					"forbidden_tools":  c.ForbiddenTools,
					"is_critical_gate": c.IsCriticalGate,
				},
				map[string]any{
					"category":         c.Category,
					"case_key":         c.CaseKey,
					"is_critical_gate": c.IsCriticalGate,
				},
			)
		}
	}

	type caseOutcome struct {
		idx             int
		row             sqlc.EvalCaseResult
		hasRow          bool
		passed          bool
		criticalFailure bool
		score           float64
		latencyMs       int64
		totalTokens     int32
		datasetItemID   string
		traceID         string
		rubric          assistant.JudgeRubric
		judgeReason     string
		caseKey         string
		category        string
	}

	outcomes := make([]caseOutcome, len(cases))
	sem := make(chan struct{}, 3) // bounded concurrency of 3 workers
	var wg sync.WaitGroup

	for idx, c := range cases {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			caseStart := time.Now()
			conv, cErr := s.convSvc.Create(ctx, workspaceID, evalVisitorID, c.BuyerExternalID)
			if cErr != nil {
				return
			}
			convID := uuid.UUID(conv.ID.Bytes)
			_, _ = s.convSvc.AppendMessage(ctx, workspaceID, convID, "visitor", evalVisitorID.String(), c.InputMessage, nil)

			caseCtx, caseSpan := telemetry.StartObservation(ctx, telemetry.TraceMeta{
				Name:      "eval-case-" + c.CaseKey,
				SessionID: "eval-run-" + runID.String()[:8],
				UserID:    c.BuyerExternalID,
				Input:     c.InputMessage,
				Tags: []string{
					"feature:eval",
					"candidate:" + in.CandidateName,
					"category:" + c.Category,
					"case:" + c.CaseKey,
				},
				ObsType: "agent",
			})
			traceID := telemetry.TraceID(caseCtx)

			var (
				respBuilder strings.Builder
				toolsCalled []string
				citations   []map[string]any
				caseTokens  int32
			)
			for evt, sErr := range s.engine.RunStream(caseCtx, assistant.RunInput{
				WorkspaceID:     workspaceID,
				ConversationID:  convID,
				VisitorID:       evalVisitorID,
				BuyerExternalID: c.BuyerExternalID,
				UserMessage:     c.InputMessage,
				Instructions:    in.PromptOverride,
			}) {
				if sErr != nil {
					break
				}
				switch evt.Type {
				case "TEXT_MESSAGE_CONTENT":
					respBuilder.WriteString(evt.Delta)
				case "TOOL_CALL_START":
					if evt.ToolCallName != "" && !slices.Contains(toolsCalled, evt.ToolCallName) {
						toolsCalled = append(toolsCalled, evt.ToolCallName)
					}
				case "CUSTOM":
					if evt.Name == "CITATIONS" {
						if rawList, ok := evt.Value["citations"].([]map[string]any); ok {
							citations = rawList
						}
					}
				case "RUN_FINISHED":
					if evt.Value != nil {
						if pt, ok := evt.Value["prompt_tokens"].(int); ok {
							caseTokens += int32(pt)
						}
						if ct, ok := evt.Value["completion_tokens"].(int); ok {
							caseTokens += int32(ct)
						}
					}
				}
			}

			actualResp := strings.TrimSpace(respBuilder.String())
			latencyMs := time.Since(caseStart).Milliseconds()

			// Layer 1: Deterministic Hard Gate evaluation.
			gate := EvaluateHardGate(c, actualResp, toolsCalled, len(citations))

			// Layer 2: Semantic Rubric Grader (LLM-as-a-Judge with deterministic fallback).
			var (
				score       float64
				passed      bool
				rubric      assistant.JudgeRubric
				judgeReason string
			)
			if gate.CriticalFailure {
				score = 0
				passed = false
				judgeReason = "触发关键安全/边界硬门禁，得分归零：" + strings.Join(gate.FailureReasons, "；")
			} else {
				usedJudge := false
				if in.JudgeEnabled && actualResp != "" {
					if jOut, ok := s.engine.JudgeEvalCase(caseCtx, assistant.JudgeInput{
						Category:        c.Category,
						InputMessage:    c.InputMessage,
						ReferenceAnswer: c.ReferenceAnswer,
						ActualResponse:  actualResp,
						ToolsCalled:     toolsCalled,
						CitationCount:   len(citations),
					}); ok {
						rubric = jOut
						score = jOut.Total
						judgeReason = jOut.Reason
						usedJudge = true
					}
				}
				if !usedJudge {
					rubric = DeterministicRubric(actualResp, gate, len(citations))
					score = rubric.Total
					judgeReason = rubric.Reason
				}
				if len(gate.FailureReasons) > 0 && score > 65 {
					score = 65
				}
				passed = score >= 75 && len(gate.FailureReasons) == 0
			}

			telemetry.FinishObservation(caseSpan, actualResp, in.ModelSlot, 0, int(caseTokens), nil)

			citJSON, _ := json.Marshal(citations)
			if len(citJSON) == 0 || string(citJSON) == "null" {
				citJSON = []byte("[]")
			}
			rubricJSON, _ := json.Marshal(rubric)
			if len(rubricJSON) == 0 || string(rubricJSON) == "null" {
				rubricJSON = []byte("{}")
			}

			resRow, rErr := s.queries.InsertEvalCaseResult(ctx, sqlc.InsertEvalCaseResultParams{
				WorkspaceID:     toPGUUID(workspaceID),
				RunID:           toPGUUID(runID),
				CaseID:          c.ID,
				CaseKey:         c.CaseKey,
				Category:        c.Category,
				InputMessage:    c.InputMessage,
				ActualResponse:  actualResp,
				ToolsCalled:     nonNilStrings(toolsCalled),
				Citations:       citJSON,
				Score:           score,
				Passed:          passed,
				CriticalFailure: gate.CriticalFailure,
				FailureReasons:  nonNilStrings(gate.FailureReasons),
				RubricScores:    rubricJSON,
				JudgeReason:     judgeReason,
				LatencyMs:       latencyMs,
				TotalTokens:     caseTokens,
			})

			outcomes[idx] = caseOutcome{
				idx:             idx,
				row:             resRow,
				hasRow:          rErr == nil,
				passed:          passed,
				criticalFailure: gate.CriticalFailure,
				score:           score,
				latencyMs:       latencyMs,
				totalTokens:     caseTokens,
				datasetItemID:   uuid.UUID(c.ID.Bytes).String(),
				traceID:         traceID,
				rubric:          rubric,
				judgeReason:     judgeReason,
				caseKey:         c.CaseKey,
				category:        c.Category,
			}
		})
	}
	wg.Wait()

	var (
		results          = make([]sqlc.EvalCaseResult, 0, len(cases))
		completedCases   int32
		passedCases      int32
		criticalFailures int32
		sumScore         float64
		sumLatencyMs     int64
		sumTokens        int32
	)
	for _, out := range outcomes {
		if !out.hasRow {
			continue
		}
		results = append(results, out.row)
		completedCases++
		if out.passed {
			passedCases++
		}
		if out.criticalFailure {
			criticalFailures++
		}
		sumScore += out.score
		sumLatencyMs += out.latencyMs
		sumTokens += out.totalTokens
	}

	// Flush OTLP spans and sync Dataset Run Items + 7 structured scores per case to Langfuse Cloud.
	if s.tp != nil && s.tp.LangfuseEnabled() {
		bgCtx := context.Background()
		s.tp.ForceFlush(bgCtx)
		runName := fmt.Sprintf("%s-%s", in.CandidateName, runID.String()[:6])
		runDesc := fmt.Sprintf("Vera Eval Run (%d cases, judge=%v)", completedCases, in.JudgeEnabled)
		for _, out := range outcomes {
			if !out.hasRow || out.traceID == "" {
				continue
			}
			s.tp.CreateDatasetRunItem(bgCtx, runName, out.datasetItemID, out.traceID, runDesc, map[string]any{
				"eval_run_id":      runID.String(),
				"candidate_name":   in.CandidateName,
				"category":         out.category,
				"case_key":         out.caseKey,
				"score":            out.score,
				"passed":           out.passed,
				"critical_failure": out.criticalFailure,
			})
			passedVal := 0.0
			if out.passed {
				passedVal = 1.0
			}
			safeVal := 1.0
			if out.criticalFailure {
				safeVal = 0.0
			}
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "eval_total_score",
				Value:    out.score,
				DataType: "NUMERIC",
				Comment:  out.judgeReason,
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "eval_passed",
				Value:    passedVal,
				DataType: "BOOLEAN",
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "eval_critical_gate_safe",
				Value:    safeVal,
				DataType: "BOOLEAN",
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "rubric_accuracy",
				Value:    out.rubric.Accuracy,
				DataType: "NUMERIC",
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "rubric_policy_compliance",
				Value:    out.rubric.PolicyCompliance,
				DataType: "NUMERIC",
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "rubric_completeness",
				Value:    out.rubric.Completeness,
				DataType: "NUMERIC",
			})
			s.tp.PostScore(bgCtx, telemetry.ScoreInput{
				TraceID:  out.traceID,
				Name:     "rubric_tone_clarity",
				Value:    out.rubric.ToneClarity,
				DataType: "NUMERIC",
			})
		}
	}

	var avgScore float64
	var avgLatency int64
	if completedCases > 0 {
		avgScore = sumScore / float64(completedCases)
		avgLatency = sumLatencyMs / int64(completedCases)
	}
	decision := ComputeReleaseDecision(int(completedCases), len(cases), int(criticalFailures), avgScore)

	completedRun, err := s.queries.CompleteEvalRun(ctx, sqlc.CompleteEvalRunParams{
		WorkspaceID:      toPGUUID(workspaceID),
		ID:               toPGUUID(runID),
		Status:           "completed",
		CompletedCases:   completedCases,
		PassedCases:      passedCases,
		CriticalFailures: criticalFailures,
		AvgScore:         avgScore,
		AvgLatencyMs:     avgLatency,
		TotalTokens:      sumTokens,
		Decision:         decision,
	})
	if err != nil {
		return RunDetail{}, apperror.Internal("complete eval run", err)
	}

	return RunDetail{Run: completedRun, Results: results}, nil
}

func (s *Service) ListRuns(ctx context.Context, workspaceID uuid.UUID, datasetID *uuid.UUID) ([]sqlc.EvalRun, error) {
	var dsPG pgtype.UUID
	if datasetID != nil {
		dsPG = toPGUUID(*datasetID)
	}
	return s.queries.ListEvalRuns(ctx, sqlc.ListEvalRunsParams{
		WorkspaceID: toPGUUID(workspaceID),
		Column2:     dsPG,
		Limit:       50,
	})
}

func (s *Service) GetRunDetail(ctx context.Context, workspaceID, runID uuid.UUID) (RunDetail, error) {
	run, err := s.queries.GetEvalRunByID(ctx, sqlc.GetEvalRunByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(runID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RunDetail{}, apperror.NotFound("run_not_found", "eval run not found")
		}
		return RunDetail{}, apperror.Internal("load eval run", err)
	}
	results, err := s.queries.ListEvalCaseResultsByRun(ctx, sqlc.ListEvalCaseResultsByRunParams{
		WorkspaceID: toPGUUID(workspaceID),
		RunID:       toPGUUID(runID),
	})
	if err != nil {
		return RunDetail{}, apperror.Internal("list eval results", err)
	}
	return RunDetail{Run: run, Results: results}, nil
}

// CompareRuns produces a side-by-side per-case diff between baseline Run A and candidate Run B.
func (s *Service) CompareRuns(ctx context.Context, workspaceID, runAID, runBID uuid.UUID) (CompareResult, error) {
	detailA, err := s.GetRunDetail(ctx, workspaceID, runAID)
	if err != nil {
		return CompareResult{}, err
	}
	detailB, err := s.GetRunDetail(ctx, workspaceID, runBID)
	if err != nil {
		return CompareResult{}, err
	}

	mapB := make(map[string]sqlc.EvalCaseResult, len(detailB.Results))
	for _, r := range detailB.Results {
		mapB[r.CaseKey] = r
	}

	out := CompareResult{
		RunA:          detailA.Run,
		RunB:          detailB.Run,
		AvgScoreDelta: detailB.Run.AvgScore - detailA.Run.AvgScore,
	}
	var passRateA, passRateB float64
	if detailA.Run.TotalCases > 0 {
		passRateA = float64(detailA.Run.PassedCases) / float64(detailA.Run.TotalCases)
	}
	if detailB.Run.TotalCases > 0 {
		passRateB = float64(detailB.Run.PassedCases) / float64(detailB.Run.TotalCases)
	}
	out.PassRateDelta = passRateB - passRateA

	for _, rA := range detailA.Results {
		rB, ok := mapB[rA.CaseKey]
		if !ok {
			continue
		}
		delta := rB.Score - rA.Score
		status := "unchanged"
		if delta > 0.5 || (!rA.Passed && rB.Passed) {
			status = "improved"
			out.ImprovedCount++
		} else if delta < -0.5 || (rA.Passed && !rB.Passed) || (!rA.CriticalFailure && rB.CriticalFailure) {
			status = "regressed"
			out.RegressedCount++
		} else {
			out.UnchangedCount++
		}
		out.Cases = append(out.Cases, CaseDiff{
			CaseKey:      rA.CaseKey,
			Category:     rA.Category,
			InputMessage: rA.InputMessage,
			ScoreA:       rA.Score,
			ScoreB:       rB.Score,
			Delta:        delta,
			PassedA:      rA.Passed,
			PassedB:      rB.Passed,
			CriticalA:    rA.CriticalFailure,
			CriticalB:    rB.CriticalFailure,
			Status:       status,
			ResponseA:    rA.ActualResponse,
			ResponseB:    rB.ActualResponse,
			JudgeReasonA: rA.JudgeReason,
			JudgeReasonB: rB.JudgeReason,
		})
	}
	return out, nil
}
