package opspro

import (
	"context"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
)

// ContextClearResult reports the timestamp of a non-destructive AI context reset barrier.
type ContextClearResult struct {
	ConversationID   string    `json:"conversation_id"`
	ContextClearedAt time.Time `json:"context_cleared_at"`
}

// ClearConversationContext inserts a non-destructive AI context clearance barrier on convID.
// Full message history remains preserved in PostgreSQL for operators, audit logs, and Auto-QA,
// while subsequent AI turns only read messages created after the barrier.
func (s *Service) ClearConversationContext(ctx context.Context, actor auth.Principal, convID uuid.UUID) (ContextClearResult, error) {
	conv, err := s.convSvc.Get(ctx, actor.WorkspaceID, convID)
	if err != nil {
		return ContextClearResult{}, err
	}
	if actor.Kind == auth.PrincipalVisitor && uuid.UUID(conv.VisitorID.Bytes) != actor.SubjectID {
		return ContextClearResult{}, apperror.Forbidden("forbidden", "conversation belongs to another visitor")
	}

	row, err := s.q.SetConversationContextClearedAt(ctx, sqlc.SetConversationContextClearedAtParams{
		ID:          toPGUUID(convID),
		WorkspaceID: toPGUUID(actor.WorkspaceID),
	})
	if err != nil {
		return ContextClearResult{}, apperror.Internal("set conversation context barrier", err)
	}
	if s.fenceSvc != nil {
		_ = s.fenceSvc.Tombstone(ctx, toPGUUID(actor.WorkspaceID), toPGUUID(convID))
	}
	_ = s.q.DeleteCompactionCheckpoint(ctx, sqlc.DeleteCompactionCheckpointParams{
		ConversationID: toPGUUID(convID),
		WorkspaceID:    toPGUUID(actor.WorkspaceID),
	})

	clearedAt := row.ContextClearedAt.Time
	if clearedAt.IsZero() {
		clearedAt = time.Now().UTC()
	}

	_, _ = s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "system", "system",
		"上下文已重置 — 以上历史完整保留归档，不再作为后续 AI 回复参考。",
		map[string]any{
			"event":      "context_cleared",
			"cleared_by": string(actor.Kind),
			"cleared_at": clearedAt.Format(time.RFC3339),
		})

	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "conversation.context_cleared", "conversation", convID.String(), map[string]any{
			"context_cleared_at": clearedAt.Format(time.RFC3339),
		})
	}
	if s.broker != nil {
		payload := map[string]any{
			"conversation_id":    convID.String(),
			"context_cleared_at": clearedAt.Format(time.RFC3339),
		}
		_ = s.broker.PublishConversation(ctx, convID, realtime.Event{Type: "CONTEXT_CLEARED", Payload: payload})
		_ = s.broker.PublishWorkspace(ctx, actor.WorkspaceID, realtime.Event{Type: "CONTEXT_CLEARED", ConversationID: convID.String(), Payload: payload})
	}

	return ContextClearResult{
		ConversationID:   convID.String(),
		ContextClearedAt: clearedAt,
	}, nil
}
