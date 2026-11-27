package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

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

// Service manages the double-key PostgreSQL tool_executions idempotency ledger.
type Service struct {
	queries *sqlc.Queries
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries}
}

// BuildIdempotencyKey derives a deterministic business idempotency key.
func BuildIdempotencyKey(conversationID uuid.UUID, toolName, targetID string) string {
	sum := sha256.Sum256([]byte(conversationID.String() + "|" + toolName + "|" + targetID))
	return fmt.Sprintf("%s:%s:%s", toolName, targetID, hex.EncodeToString(sum[:8]))
}

// ExecuteIdempotent runs fn at most once per (workspace_id, idempotency_key).
// - If already succeeded, returns the cached result without re-invoking fn.
// - If pending or uncertain, refuses to retry and returns ErrUncertainExecution.
// - If fn returns ecommerce.ErrTimeoutAfterCommit, marks the ledger uncertain.
func (s *Service) ExecuteIdempotent(
	ctx context.Context,
	req WriteRequest,
	fn func(context.Context) (any, error),
) (json.RawMessage, error) {
	wsUUID := pgtype.UUID{Bytes: req.WorkspaceID, Valid: true}

	existing, err := s.queries.GetToolExecutionByIdempotencyKey(ctx, sqlc.GetToolExecutionByIdempotencyKeyParams{
		WorkspaceID:    wsUUID,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err == nil {
		switch existing.Status {
		case "succeeded":
			return json.RawMessage(existing.Result), nil
		case "uncertain", "pending":
			return nil, fmt.Errorf("%w (idempotency_key=%s)", ErrUncertainExecution, req.IdempotencyKey)
		case "failed":
			return nil, fmt.Errorf("previous execution failed: %s", existing.ErrorMessage)
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lookup tool execution ledger: %w", err)
	}

	argsJSON, _ := json.Marshal(req.Arguments)
	if len(argsJSON) == 0 {
		argsJSON = []byte(`{}`)
	}

	rec, err := s.queries.CreateToolExecution(ctx, sqlc.CreateToolExecutionParams{
		WorkspaceID:    wsUUID,
		ConversationID: pgtype.UUID{Bytes: req.ConversationID, Valid: true},
		ToolCallID:     req.ToolCallID,
		IdempotencyKey: req.IdempotencyKey,
		ToolName:       req.ToolName,
		Arguments:      argsJSON,
		Status:         "pending",
	})
	if err != nil {
		return nil, fmt.Errorf("insert pending tool execution: %w", err)
	}

	res, execErr := fn(ctx)
	if execErr != nil {
		status := "failed"
		if ue, ok := errors.AsType[UncertainError](execErr); ok && ue.IsUncertainOutcome() {
			status = "uncertain"
		}
		_, _ = s.queries.UpdateToolExecution(ctx, sqlc.UpdateToolExecutionParams{
			ID:           rec.ID,
			Status:       status,
			Result:       []byte(`{}`),
			ErrorMessage: execErr.Error(),
		})
		if status == "uncertain" {
			return nil, fmt.Errorf("%w: %v", ErrUncertainExecution, execErr)
		}
		return nil, execErr
	}

	resJSON, _ := json.Marshal(res)
	if len(resJSON) == 0 {
		resJSON = []byte(`{}`)
	}
	if _, err := s.queries.UpdateToolExecution(ctx, sqlc.UpdateToolExecutionParams{
		ID:           rec.ID,
		Status:       "succeeded",
		Result:       resJSON,
		ErrorMessage: "",
	}); err != nil {
		return nil, fmt.Errorf("mark tool execution succeeded: %w", err)
	}

	return json.RawMessage(resJSON), nil
}

// ListByConversation returns all tool execution ledger records for a conversation.
func (s *Service) ListByConversation(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.ToolExecution, error) {
	return s.queries.ListToolExecutionsByConversation(ctx, sqlc.ListToolExecutionsByConversationParams{
		WorkspaceID:    pgtype.UUID{Bytes: workspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
	})
}
