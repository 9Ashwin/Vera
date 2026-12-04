package assistant

import (
	"context"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

// ConversationStore is the narrow consumer-defined port required by the Assistant runtime
// for reading prior conversation history and persisting assistant replies.
type ConversationStore interface {
	ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error)
	AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderType, content string, metadata map[string]any) (sqlc.Message, error)
}
