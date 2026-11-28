package evalstudio

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreateDatasetInput creates or updates a versioned Evaluation Dataset.
type CreateDatasetInput struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

// CreateCaseInput adds a golden or regression test case to a dataset.
type CreateCaseInput struct {
	CaseKey          string   `json:"case_key"`
	Category         string   `json:"category"`
	BuyerExternalID  string   `json:"buyer_external_id"`
	InputMessage     string   `json:"input_message"`
	ReferenceAnswer  string   `json:"reference_answer"`
	ExpectedTools    []string `json:"expected_tools"`
	ForbiddenTools   []string `json:"forbidden_tools"`
	MustContain      []string `json:"must_contain"`
	MustNotContain   []string `json:"must_not_contain"`
	RequireCitations bool     `json:"require_citations"`
	IsCriticalGate   bool     `json:"is_critical_gate"`
}

// RunExperimentInput configures a reproducible Experiment Run over a fixed dataset.
type RunExperimentInput struct {
	DatasetID      uuid.UUID
	CandidateName  string
	ModelSlot      string // primary | fast | fallback
	PromptOverride string
	JudgeEnabled   bool
	CreatedBy      *uuid.UUID
}

// RunDetail bundles an Experiment Run with all per-case evidence results.
type RunDetail struct {
	Run     sqlc.EvalRun          `json:"run"`
	Results []sqlc.EvalCaseResult `json:"results"`
}

// CaseDiff compares one dataset case across Run A and Run B.
type CaseDiff struct {
	CaseKey      string  `json:"case_key"`
	Category     string  `json:"category"`
	InputMessage string  `json:"input_message"`
	ScoreA       float64 `json:"score_a"`
	ScoreB       float64 `json:"score_b"`
	Delta        float64 `json:"delta"`
	PassedA      bool    `json:"passed_a"`
	PassedB      bool    `json:"passed_b"`
	CriticalA    bool    `json:"critical_a"`
	CriticalB    bool    `json:"critical_b"`
	Status       string  `json:"status"` // improved | regressed | unchanged
	ResponseA    string  `json:"response_a"`
	ResponseB    string  `json:"response_b"`
	JudgeReasonA string  `json:"judge_reason_a"`
	JudgeReasonB string  `json:"judge_reason_b"`
}

// CompareResult summarizes Run A vs Run B side-by-side.
type CompareResult struct {
	RunA           sqlc.EvalRun `json:"run_a"`
	RunB           sqlc.EvalRun `json:"run_b"`
	AvgScoreDelta  float64      `json:"avg_score_delta"`
	PassRateDelta  float64      `json:"pass_rate_delta"`
	ImprovedCount  int          `json:"improved_count"`
	RegressedCount int          `json:"regressed_count"`
	UnchangedCount int          `json:"unchanged_count"`
	Cases          []CaseDiff   `json:"cases"`
}

// Service manages Evaluation Datasets, Dual-Layer Experiment Runs, Langfuse Sync, Badcase Promotion, and Version Diffs.
type Service struct {
	queries *sqlc.Queries
	convSvc *conversation.Service
	engine  *assistant.Engine
	tp      *telemetry.Provider
}

func NewService(queries *sqlc.Queries, convSvc *conversation.Service, engine *assistant.Engine, tps ...*telemetry.Provider) *Service {
	var tp *telemetry.Provider
	if len(tps) > 0 {
		tp = tps[0]
	}
	return &Service{
		queries: queries,
		convSvc: convSvc,
		engine:  engine,
		tp:      tp,
	}
}

func (s *Service) ListDatasets(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.ListEvalDatasetsRow, error) {
	return s.queries.ListEvalDatasets(ctx, toPGUUID(workspaceID))
}

func (s *Service) CreateDataset(ctx context.Context, workspaceID uuid.UUID, in CreateDatasetInput) (sqlc.EvalDataset, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return sqlc.EvalDataset{}, apperror.BadRequest("empty_name", "dataset name is required")
	}
	if strings.TrimSpace(in.Version) == "" {
		in.Version = "v1"
	}
	return s.queries.UpsertEvalDataset(ctx, sqlc.UpsertEvalDatasetParams{
		WorkspaceID: toPGUUID(workspaceID),
		Name:        in.Name,
		Version:     strings.TrimSpace(in.Version),
		Description: strings.TrimSpace(in.Description),
	})
}

func (s *Service) ListCases(ctx context.Context, workspaceID, datasetID uuid.UUID) ([]sqlc.EvalCase, error) {
	return s.queries.ListEvalCasesByDataset(ctx, sqlc.ListEvalCasesByDatasetParams{
		WorkspaceID: toPGUUID(workspaceID),
		DatasetID:   toPGUUID(datasetID),
	})
}

func (s *Service) UpsertCase(ctx context.Context, workspaceID, datasetID uuid.UUID, in CreateCaseInput, sourceFeedbackID *uuid.UUID) (sqlc.EvalCase, error) {
	in.InputMessage = strings.TrimSpace(in.InputMessage)
	if in.InputMessage == "" {
		return sqlc.EvalCase{}, apperror.BadRequest("empty_input", "input_message is required")
	}
	if strings.TrimSpace(in.CaseKey) == "" {
		in.CaseKey = "case-" + uuid.NewString()[:8]
	}
	if in.Category == "" {
		in.Category = "policy_rag"
	}
	if in.BuyerExternalID == "" {
		in.BuyerExternalID = "buyer-alice"
	}
	var srcFB pgtype.UUID
	if sourceFeedbackID != nil {
		srcFB = toPGUUID(*sourceFeedbackID)
	}
	return s.queries.UpsertEvalCase(ctx, sqlc.UpsertEvalCaseParams{
		WorkspaceID:      toPGUUID(workspaceID),
		DatasetID:        toPGUUID(datasetID),
		CaseKey:          strings.TrimSpace(in.CaseKey),
		Category:         in.Category,
		BuyerExternalID:  in.BuyerExternalID,
		InputMessage:     in.InputMessage,
		ReferenceAnswer:  strings.TrimSpace(in.ReferenceAnswer),
		ExpectedTools:    nonNilStrings(in.ExpectedTools),
		ForbiddenTools:   nonNilStrings(in.ForbiddenTools),
		MustContain:      nonNilStrings(in.MustContain),
		MustNotContain:   nonNilStrings(in.MustNotContain),
		RequireCitations: in.RequireCitations,
		IsCriticalGate:   in.IsCriticalGate,
		SourceFeedbackID: srcFB,
	})
}

func (s *Service) DeleteCase(ctx context.Context, workspaceID, caseID uuid.UUID) error {
	return s.queries.DeleteEvalCase(ctx, sqlc.DeleteEvalCaseParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(caseID),
	})
}

// PromoteFeedbackToCase converts a negative production Message Feedback row into a permanent regression Eval Case.
func (s *Service) PromoteFeedbackToCase(ctx context.Context, workspaceID, feedbackID uuid.UUID, datasetID *uuid.UUID) (sqlc.EvalCase, error) {
	fb, err := s.queries.GetFeedbackWithMessageByID(ctx, sqlc.GetFeedbackWithMessageByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(feedbackID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.EvalCase{}, apperror.NotFound("feedback_not_found", "message feedback not found")
		}
		return sqlc.EvalCase{}, apperror.Internal("load feedback", err)
	}

	var targetDSID uuid.UUID
	if datasetID != nil && *datasetID != uuid.Nil {
		targetDSID = *datasetID
	} else {
		datasets, dErr := s.ListDatasets(ctx, workspaceID)
		if dErr != nil || len(datasets) == 0 {
			return sqlc.EvalCase{}, apperror.NotFound("dataset_not_found", "no evaluation dataset available")
		}
		targetDSID = uuid.UUID(datasets[0].ID.Bytes)
	}

	// Find the visitor prompt immediately preceding the downvoted assistant message.
	msgs, _ := s.convSvc.ListMessages(ctx, workspaceID, uuid.UUID(fb.ConversationID.Bytes))
	inputPrompt := ""
	for _, m := range msgs {
		if m.ID == fb.MessageID {
			break
		}
		if m.Role == "visitor" && strings.TrimSpace(m.Content) != "" {
			inputPrompt = m.Content
		}
	}
	if inputPrompt == "" {
		inputPrompt = "复现线上负反馈问题：" + fb.Reason
	}

	ref := fmt.Sprintf("线上负反馈原因：%s。原回复存在不足，请给出更准确、完整且有政策依据的答复。", fb.Reason)
	return s.UpsertCase(ctx, workspaceID, targetDSID, CreateCaseInput{
		CaseKey:         "badcase-" + feedbackID.String()[:8],
		Category:        "badcase_regression",
		BuyerExternalID: fb.VisitorExternalID,
		InputMessage:    inputPrompt,
		ReferenceAnswer: ref,
		IsCriticalGate:  false,
	}, &feedbackID)
}

func toPGUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
