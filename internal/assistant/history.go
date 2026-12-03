package assistant

import (
	"context"
	"fmt"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/genai"
)

// ConversationStore is the narrow consumer-defined port required by the Assistant runtime
// for reading prior conversation history and persisting assistant replies.
type ConversationStore interface {
	ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error)
	AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderType, content string, metadata map[string]any) (sqlc.Message, error)
}

const maxRawHistoryMessages = 20

// LoadConversationHistory loads prior PostgreSQL messages as ADK *genai.Content turns via adkruntime.BuildPromptContents.
// It honors context_cleared barriers, strips private internal notes (metadata.visibility == "internal"),
// excludes the trailing visitor message, and compacts older turns when count exceeds maxRawHistoryMessages.
func LoadConversationHistory(ctx context.Context, convSvc ConversationStore, workspaceID, convID uuid.UUID) ([]*genai.Content, error) {
	if convSvc == nil || convID == uuid.Nil {
		return nil, nil
	}
	rows, err := convSvc.ListMessages(ctx, workspaceID, convID)
	if err != nil {
		return nil, fmt.Errorf("load pg history: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return adkruntime.BuildPromptContents(rows, adkruntime.PromptHistoryOptions{
		MaxRawMessages:         maxRawHistoryMessages,
		ExcludeTrailingVisitor: true,
	}), nil
}
