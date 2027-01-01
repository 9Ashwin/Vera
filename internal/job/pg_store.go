package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// PGStore is a PostgreSQL-backed Store built on sqlc queries.
type PGStore struct {
	queries *sqlc.Queries
}

var _ Store = (*PGStore)(nil)

// NewPGStore constructs a durable job Store.
func NewPGStore(queries *sqlc.Queries) *PGStore {
	return &PGStore{queries: queries}
}

func (s *PGStore) Create(ctx context.Context, j Job) (Job, error) {
	if s == nil || s.queries == nil {
		return Job{}, errors.New("job: nil pg store")
	}
	wsID, err := parseWorkspaceUUID(j.WorkspaceID)
	if err != nil {
		return Job{}, err
	}
	payload, err := marshalPayload(j.Payload)
	if err != nil {
		return Job{}, err
	}
	logs, err := marshalLogs(j.Logs)
	if err != nil {
		return Job{}, err
	}
	steps, err := marshalSteps(j.Steps)
	if err != nil {
		return Job{}, err
	}
	row, err := s.queries.CreateSupportJob(ctx, sqlc.CreateSupportJobParams{
		ID:                   j.ID,
		WorkspaceID:          wsID,
		ConversationID:       j.ConversationID,
		Kind:                 j.Kind,
		Title:                j.Title,
		Status:               string(j.Status),
		Payload:              payload,
		CheckIntervalSeconds: int32(j.CheckIntervalSeconds),
		Deadline:             toPGTimestamptz(j.Deadline),
		Revision:             int32(j.Revision),
		PlanVersion:          int32(j.PlanVersion),
		ReplanCount:          int32(j.ReplanCount),
		LastReplanReason:     j.LastReplanReason,
		LastScanAt:           toPGTimestamptz(j.LastScanAt),
		NextScanAt:           toPGTimestamptz(j.NextScanAt),
		LastError:            j.LastError,
		ResultSummary:        j.ResultSummary,
		Logs:                 logs,
		CreatedAt:            toPGTimestamptz(&j.CreatedAt),
		UpdatedAt:            toPGTimestamptz(&j.UpdatedAt),
		Steps:                steps,
	})
	if err != nil {
		return Job{}, fmt.Errorf("job: create: %w", err)
	}
	return jobFromRow(row)
}

func (s *PGStore) Get(ctx context.Context, id string) (Job, error) {
	if s == nil || s.queries == nil {
		return Job{}, errors.New("job: nil pg store")
	}
	row, err := s.queries.GetSupportJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("job: get: %w", err)
	}
	return jobFromRow(row)
}

func (s *PGStore) List(ctx context.Context, workspaceID string) ([]Job, error) {
	if s == nil || s.queries == nil {
		return nil, errors.New("job: nil pg store")
	}
	var (
		rows []sqlc.SupportJob
		err  error
	)
	if workspaceID == "" {
		rows, err = s.queries.ListAllSupportJobs(ctx)
	} else {
		wsID, parseErr := parseWorkspaceUUID(workspaceID)
		if parseErr != nil {
			return nil, parseErr
		}
		rows, err = s.queries.ListSupportJobsByWorkspace(ctx, wsID)
	}
	if err != nil {
		return nil, fmt.Errorf("job: list: %w", err)
	}
	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		j, convErr := jobFromRow(row)
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *PGStore) Update(ctx context.Context, j Job) (Job, error) {
	if s == nil || s.queries == nil {
		return Job{}, errors.New("job: nil pg store")
	}
	wsID, err := parseWorkspaceUUID(j.WorkspaceID)
	if err != nil {
		return Job{}, err
	}
	payload, err := marshalPayload(j.Payload)
	if err != nil {
		return Job{}, err
	}
	logs, err := marshalLogs(j.Logs)
	if err != nil {
		return Job{}, err
	}
	steps, err := marshalSteps(j.Steps)
	if err != nil {
		return Job{}, err
	}
	row, err := s.queries.UpdateSupportJob(ctx, sqlc.UpdateSupportJobParams{
		ID:                   j.ID,
		WorkspaceID:          wsID,
		ConversationID:       j.ConversationID,
		Kind:                 j.Kind,
		Title:                j.Title,
		Status:               string(j.Status),
		Payload:              payload,
		CheckIntervalSeconds: int32(j.CheckIntervalSeconds),
		Deadline:             toPGTimestamptz(j.Deadline),
		Revision:             int32(j.Revision) + 1,
		PlanVersion:          int32(j.PlanVersion),
		ReplanCount:          int32(j.ReplanCount),
		LastReplanReason:     j.LastReplanReason,
		LastScanAt:           toPGTimestamptz(j.LastScanAt),
		NextScanAt:           toPGTimestamptz(j.NextScanAt),
		LastError:            j.LastError,
		ResultSummary:        j.ResultSummary,
		Logs:                 logs,
		UpdatedAt:            toPGTimestamptz(&j.UpdatedAt),
		Revision_2:           int32(j.Revision),
		Steps:                steps,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrRevisionConflict
	}
	if err != nil {
		return Job{}, fmt.Errorf("job: update: %w", err)
	}
	return jobFromRow(row)
}

func parseWorkspaceUUID(raw string) (pgtype.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("%w: invalid workspace id", ErrInvalidConfig)
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}

func marshalPayload(payload map[string]any) (json.RawMessage, error) {
	if payload == nil {
		return json.RawMessage("{}"), nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: encode payload: %v", ErrInvalidConfig, err)
	}
	return b, nil
}

func marshalLogs(logs []LogEntry) (json.RawMessage, error) {
	if logs == nil {
		return json.RawMessage("[]"), nil
	}
	b, err := json.Marshal(logs)
	if err != nil {
		return nil, fmt.Errorf("job: encode logs: %w", err)
	}
	return b, nil
}

func marshalSteps(steps []JobStep) (json.RawMessage, error) {
	if len(steps) == 0 {
		return json.RawMessage("[]"), nil
	}
	b, err := json.Marshal(steps)
	if err != nil {
		return nil, fmt.Errorf("job: encode steps: %w", err)
	}
	return b, nil
}

func parseSteps(raw json.RawMessage) ([]JobStep, error) {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "[]" {
		return nil, nil
	}
	var steps []JobStep
	if err := json.Unmarshal(raw, &steps); err != nil {
		return nil, fmt.Errorf("job: decode steps: %w", err)
	}
	if len(steps) == 0 {
		return nil, nil
	}
	return steps, nil
}

func toPGTimestamptz(t *time.Time) pgtype.Timestamptz {
	if t == nil || t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func fromPGTimestamptz(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}

func fromPGTimestamptzValue(t pgtype.Timestamptz) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}

func jobFromRow(row sqlc.SupportJob) (Job, error) {
	j := Job{
		ID:                   row.ID,
		WorkspaceID:          uuid.UUID(row.WorkspaceID.Bytes).String(),
		ConversationID:       row.ConversationID,
		Kind:                 row.Kind,
		Title:                row.Title,
		Status:               Status(row.Status),
		CheckIntervalSeconds: int(row.CheckIntervalSeconds),
		Deadline:             fromPGTimestamptz(row.Deadline),
		Revision:             int(row.Revision),
		PlanVersion:          int(row.PlanVersion),
		ReplanCount:          int(row.ReplanCount),
		LastReplanReason:     row.LastReplanReason,
		LastScanAt:           fromPGTimestamptz(row.LastScanAt),
		NextScanAt:           fromPGTimestamptz(row.NextScanAt),
		LastError:            row.LastError,
		ResultSummary:        row.ResultSummary,
		CreatedAt:            fromPGTimestamptzValue(row.CreatedAt),
		UpdatedAt:            fromPGTimestamptzValue(row.UpdatedAt),
	}
	if len(row.Payload) > 0 && string(row.Payload) != "null" {
		if err := json.Unmarshal(row.Payload, &j.Payload); err != nil {
			return Job{}, fmt.Errorf("job: decode payload: %w", err)
		}
	}
	if len(row.Logs) > 0 && string(row.Logs) != "null" {
		if err := json.Unmarshal(row.Logs, &j.Logs); err != nil {
			return Job{}, fmt.Errorf("job: decode logs: %w", err)
		}
	}
	steps, err := parseSteps(row.Steps)
	if err != nil {
		return Job{}, err
	}
	j.Steps = steps
	return j, nil
}
