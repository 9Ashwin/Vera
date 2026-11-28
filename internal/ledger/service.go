package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const ledgerWritebackTimeout = 5 * time.Second

// ErrUncertainExecution is returned when a prior write attempt ended in pending/uncertain state;
// callers MUST NOT automatically retry and should escalate or reconcile externally.
var ErrUncertainExecution = errors.New("tool execution is in uncertain state; automatic retry is prohibited")

// UncertainError is optionally implemented by upstream errors whose commit status is unknown.
type UncertainError interface {
	error
	IsUncertainOutcome() bool
}

// WriteRequest identifies a state-changing tool invocation tracked in tool_executions.
type WriteRequest struct {
	WorkspaceID    uuid.UUID
	ConversationID uuid.UUID
	ToolCallID     string
	IdempotencyKey string
	ToolName       string
	Arguments      map[string]any
}

type ledgerStore interface {
	ClaimToolExecution(ctx context.Context, arg sqlc.ClaimToolExecutionParams) (sqlc.ToolExecution, error)
	GetToolExecutionByIdempotencyKey(ctx context.Context, arg sqlc.GetToolExecutionByIdempotencyKeyParams) (sqlc.ToolExecution, error)
	UpdateToolExecution(ctx context.Context, arg sqlc.UpdateToolExecutionParams) (sqlc.ToolExecution, error)
	ListToolExecutionsByConversation(ctx context.Context, arg sqlc.ListToolExecutionsByConversationParams) ([]sqlc.ToolExecution, error)
}

// Service manages the double-key PostgreSQL tool_executions idempotency ledger.
type Service struct {
	queries ledgerStore
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries}
}

func newServiceWithStore(store ledgerStore) *Service {
	return &Service{queries: store}
}

// BuildIdempotencyKey derives a deterministic business idempotency key.
func BuildIdempotencyKey(conversationID uuid.UUID, toolName, targetID string) string {
	sum := sha256.Sum256([]byte(conversationID.String() + "|" + toolName + "|" + targetID))
	return fmt.Sprintf("%s:%s:%s", toolName, targetID, hex.EncodeToString(sum[:8]))
}

// ExecuteIdempotent runs fn at most once per (workspace_id, idempotency_key).
// It atomically claims the execution slot via INSERT ... ON CONFLICT DO NOTHING:
//   - If the claim conflicts with an existing row, routes cleanly through the persisted state
//     (succeeded -> cached result, pending/uncertain -> ErrUncertainExecution, failed -> prior error).
//   - If the claim succeeds, runs fn and persists the terminal state using a detached bounded
//     write-back context so caller cancellation cannot strand the row in pending.
func (s *Service) ExecuteIdempotent(
	ctx context.Context,
	req WriteRequest,
	fn func(context.Context) (any, error),
) (json.RawMessage, error) {
	wsUUID := pgtype.UUID{Bytes: req.WorkspaceID, Valid: true}

	argsJSON, err := json.Marshal(req.Arguments)
	if err != nil {
		return nil, fmt.Errorf("marshal tool execution arguments: %w", err)
	}
	if len(argsJSON) == 0 || string(argsJSON) == "null" {
		argsJSON = []byte(`{}`)
	}

	rec, err := s.queries.ClaimToolExecution(ctx, sqlc.ClaimToolExecutionParams{
		WorkspaceID:    wsUUID,
		ConversationID: pgtype.UUID{Bytes: req.ConversationID, Valid: true},
		ToolCallID:     req.ToolCallID,
		IdempotencyKey: req.IdempotencyKey,
		ToolName:       req.ToolName,
		Arguments:      argsJSON,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.resolveExistingExecution(ctx, wsUUID, req.IdempotencyKey)
	}
	if err != nil {
		return nil, fmt.Errorf("claim pending tool execution: %w", err)
	}

	res, execErr := fn(ctx)
	logCtx := context.WithoutCancel(ctx)
	writeCtx, cancel := context.WithTimeout(logCtx, ledgerWritebackTimeout)
	defer cancel()

	if execErr != nil {
		status := "failed"
		if ue, ok := errors.AsType[UncertainError](execErr); ok && ue.IsUncertainOutcome() {
			status = "uncertain"
		}
		_, updateErr := s.queries.UpdateToolExecution(writeCtx, sqlc.UpdateToolExecutionParams{
			ID:           rec.ID,
			Status:       status,
			Result:       []byte(`{}`),
			ErrorMessage: execErr.Error(),
		})
		baseErr := execErr
		if status == "uncertain" {
			baseErr = fmt.Errorf("%w: %w", ErrUncertainExecution, execErr)
		}
		if updateErr != nil {
			slog.ErrorContext(logCtx, "failed to persist tool execution error state",
				"workspace_id", req.WorkspaceID,
				"idempotency_key", req.IdempotencyKey,
				"target_status", status,
				"error", updateErr,
			)
			return nil, errors.Join(baseErr, fmt.Errorf("persist ledger status %s: %w", status, updateErr))
		}
		return nil, baseErr
	}

	resJSON, err := json.Marshal(res)
	if err != nil {
		// Side effect already ran; mark ledger uncertain so callers never retry blindly.
		_, updateErr := s.queries.UpdateToolExecution(writeCtx, sqlc.UpdateToolExecutionParams{
			ID:           rec.ID,
			Status:       "uncertain",
			Result:       []byte(`{}`),
			ErrorMessage: fmt.Sprintf("marshal tool execution result: %v", err),
		})
		baseErr := fmt.Errorf("%w: marshal tool execution result: %w", ErrUncertainExecution, err)
		if updateErr != nil {
			slog.ErrorContext(logCtx, "failed to persist tool execution uncertain state after marshal error",
				"workspace_id", req.WorkspaceID,
				"idempotency_key", req.IdempotencyKey,
				"error", updateErr,
			)
			return nil, errors.Join(baseErr, fmt.Errorf("persist ledger status uncertain: %w", updateErr))
		}
		return nil, baseErr
	}
	if len(resJSON) == 0 || string(resJSON) == "null" {
		resJSON = []byte(`{}`)
	}
	if _, err := s.queries.UpdateToolExecution(writeCtx, sqlc.UpdateToolExecutionParams{
		ID:           rec.ID,
		Status:       "succeeded",
		Result:       resJSON,
		ErrorMessage: "",
	}); err != nil {
		slog.ErrorContext(logCtx, "failed to persist tool execution succeeded state",
			"workspace_id", req.WorkspaceID,
			"idempotency_key", req.IdempotencyKey,
			"error", err,
		)
		return nil, fmt.Errorf("%w: mark tool execution succeeded: %w", ErrUncertainExecution, err)
	}

	return json.RawMessage(resJSON), nil
}

func (s *Service) resolveExistingExecution(ctx context.Context, wsUUID pgtype.UUID, idempotencyKey string) (json.RawMessage, error) {
	existing, err := s.queries.GetToolExecutionByIdempotencyKey(ctx, sqlc.GetToolExecutionByIdempotencyKeyParams{
		WorkspaceID:    wsUUID,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return nil, fmt.Errorf("lookup conflicted tool execution ledger: %w", err)
	}
	switch existing.Status {
	case "succeeded":
		return json.RawMessage(existing.Result), nil
	case "uncertain", "pending":
		return nil, fmt.Errorf("%w (idempotency_key=%s)", ErrUncertainExecution, idempotencyKey)
	case "failed":
		return nil, fmt.Errorf("previous execution failed: %s", existing.ErrorMessage)
	default:
		return nil, fmt.Errorf("unexpected tool execution status %q (idempotency_key=%s)", existing.Status, idempotencyKey)
	}
}

// ListByConversation returns all tool execution ledger records for a conversation.
func (s *Service) ListByConversation(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.ToolExecution, error) {
	return s.queries.ListToolExecutionsByConversation(ctx, sqlc.ListToolExecutionsByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
}
