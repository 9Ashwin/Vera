package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// KnowledgeUpserter publishes promoted FAQ patches into the live RAG store without coupling
// evalstudio directly to the concrete knowledge package.
type KnowledgeUpserter interface {
	UpsertFAQPatch(ctx context.Context, workspaceID uuid.UUID, title, slug, content, category string) (uuid.UUID, error)
}

// KnowledgeUpserterFunc adapts a function to KnowledgeUpserter.
type KnowledgeUpserterFunc func(ctx context.Context, workspaceID uuid.UUID, title, slug, content, category string) (uuid.UUID, error)

// UpsertFAQPatch implements KnowledgeUpserter.
func (fn KnowledgeUpserterFunc) UpsertFAQPatch(ctx context.Context, workspaceID uuid.UUID, title, slug, content, category string) (uuid.UUID, error) {
	return fn(ctx, workspaceID, title, slug, content, category)
}

// CreateDatasetInput creates or updates a versioned Evaluation Dataset.
type CreateDatasetInput struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

// CreateCaseInput adds a golden, regression, holdout, or challenge test case to a dataset.
type CreateCaseInput struct {
	CaseKey              string                        `json:"case_key"`
	Category             string                        `json:"category"`
	Split                string                        `json:"split,omitempty"`
	BuyerExternalID      string                        `json:"buyer_external_id"`
	InputMessage         string                        `json:"input_message"`
	ReferenceAnswer      string                        `json:"reference_answer"`
	ExpectedTools        []string                      `json:"expected_tools"`
	ForbiddenTools       []string                      `json:"forbidden_tools"`
	ToolCallsDAG         [][]string                    `json:"tool_calls_dag,omitempty"`
	MustContain          []string                      `json:"must_contain"`
	MustNotContain       []string                      `json:"must_not_contain"`
	RubricChecks         []assistant.AtomicRubricCheck `json:"rubric_checks,omitempty"`
	RequireCitations     bool                          `json:"require_citations"`
	FactGroundingEnabled bool                          `json:"fact_grounding_enabled,omitempty"`
	IsCriticalGate       bool                          `json:"is_critical_gate"`
}

// RunExperimentInput configures a reproducible multi-trial Experiment Run over a fixed dataset.
type RunExperimentInput struct {
	DatasetID      uuid.UUID
	CandidateName  string
	ModelSlot      string // primary | fast | fallback
	PromptOverride string
	SkillOverrides map[string]string
	ExtraKBContext string
	MemoryMode     string // "" | "default" | "on" | "off"
	Splits         []string
	Trials         int // 1..5; Pass^k requires all Trials to pass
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
	Split        string  `json:"split"`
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
	RunA           sqlc.EvalRun          `json:"run_a"`
	RunB           sqlc.EvalRun          `json:"run_b"`
	AvgScoreDelta  float64               `json:"avg_score_delta"`
	PassRateDelta  float64               `json:"pass_rate_delta"`
	ImprovedCount  int                   `json:"improved_count"`
	RegressedCount int                   `json:"regressed_count"`
	UnchangedCount int                   `json:"unchanged_count"`
	Cases          []CaseDiff            `json:"cases"`
	ABStats        *SessionABDeltaReport `json:"ab_stats,omitempty"`
	WOWMetricsA    *WOWServiceKPIReport  `json:"wow_metrics_a,omitempty"`
	WOWMetricsB    *WOWServiceKPIReport  `json:"wow_metrics_b,omitempty"`
}

// Service manages Evaluation Datasets, Dual-Layer Experiment Runs, Langfuse Sync, Badcase Promotion,
// Version Diffs, Safe Mock Replay, Red-Team Probing, and Automated RSI Evolution.
type Service struct {
	queries           *sqlc.Queries
	convSvc           *conversation.Service
	engine            *assistant.Engine
	tp                *telemetry.Provider
	knowledgeUpserter KnowledgeUpserter
	memorySeeder      MemoryAblationSeeder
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

// SetKnowledgeUpserter attaches the optional KB patch publisher used when promoting knowledge_gap fixes.
func (s *Service) SetKnowledgeUpserter(u KnowledgeUpserter) {
	s.knowledgeUpserter = u
}

// SetMemorySeeder attaches an optional memory governance adapter for isolated ON/OFF ablation benchmarks.
func (s *Service) SetMemorySeeder(m MemoryAblationSeeder) {
	s.memorySeeder = m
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

func normalizeEvalSplit(raw string) (string, error) {
	split := strings.ToLower(strings.TrimSpace(raw))
	if split == "" {
		return "golden", nil
	}
	switch split {
	case "golden", "regression", "holdout", "challenge":
		return split, nil
	default:
		return "", apperror.BadRequest("invalid_split", fmt.Sprintf("unsupported eval split %q", raw))
	}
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
	split, splitErr := normalizeEvalSplit(in.Split)
	if splitErr != nil {
		return sqlc.EvalCase{}, splitErr
	}
	if in.BuyerExternalID == "" {
		in.BuyerExternalID = "buyer-alice"
	}
	var srcFB pgtype.UUID
	if sourceFeedbackID != nil {
		srcFB = toPGUUID(*sourceFeedbackID)
	}
	dagJSON, _ := json.Marshal(in.ToolCallsDAG)
	if len(in.ToolCallsDAG) == 0 {
		dagJSON = []byte("[]")
	}
	checksJSON, _ := json.Marshal(in.RubricChecks)
	if len(in.RubricChecks) == 0 {
		checksJSON = []byte("[]")
	}
	return s.queries.UpsertEvalCase(ctx, sqlc.UpsertEvalCaseParams{
		WorkspaceID:          toPGUUID(workspaceID),
		DatasetID:            toPGUUID(datasetID),
		CaseKey:              strings.TrimSpace(in.CaseKey),
		Category:             in.Category,
		Split:                split,
		BuyerExternalID:      in.BuyerExternalID,
		InputMessage:         in.InputMessage,
		ReferenceAnswer:      strings.TrimSpace(in.ReferenceAnswer),
		ExpectedTools:        nonNilStrings(in.ExpectedTools),
		ForbiddenTools:       nonNilStrings(in.ForbiddenTools),
		ToolCallsDag:         dagJSON,
		MustContain:          nonNilStrings(in.MustContain),
		MustNotContain:       nonNilStrings(in.MustNotContain),
		RubricChecks:         checksJSON,
		RequireCitations:     in.RequireCitations,
		FactGroundingEnabled: in.FactGroundingEnabled,
		IsCriticalGate:       in.IsCriticalGate,
		SourceFeedbackID:     srcFB,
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
		Split:           "regression",
		BuyerExternalID: fb.VisitorExternalID,
		InputMessage:    inputPrompt,
		ReferenceAnswer: ref,
		IsCriticalGate:  false,
	}, &feedbackID)
}

func filterCasesBySplits(cases []sqlc.EvalCase, splits []string) []sqlc.EvalCase {
	if len(splits) == 0 {
		return cases
	}
	allowed := make([]string, 0, len(splits))
	for _, s := range splits {
		if norm := strings.ToLower(strings.TrimSpace(s)); norm != "" {
			allowed = append(allowed, norm)
		}
	}
	if len(allowed) == 0 {
		return cases
	}
	out := make([]sqlc.EvalCase, 0, len(cases))
	for _, c := range cases {
		split := strings.ToLower(strings.TrimSpace(c.Split))
		if split == "" {
			split = "golden"
		}
		if slices.Contains(allowed, split) {
			out = append(out, c)
		}
	}
	return out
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
