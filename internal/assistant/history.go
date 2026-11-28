package assistant

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/felinics/twilight/sdk"
	"github.com/google/uuid"
)

// ConversationStore is the narrow consumer-defined port required by the Assistant runtime
// for reading prior conversation history and persisting assistant replies.
type ConversationStore interface {
	ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error)
	AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderType, content string, metadata map[string]any) (sqlc.Message, error)
}

const maxRawHistoryMessages = 20

// LoadConversationHistory loads prior PostgreSQL messages as Twilight SDK messages.
// It applies sliding-window compaction when message count exceeds maxRawHistoryMessages,
// summarizing earlier turns while preserving recent messages verbatim.
func LoadConversationHistory(ctx context.Context, convSvc ConversationStore, workspaceID, convID uuid.UUID) ([]sdk.Message, error) {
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

	// Exclude the trailing visitor message because callers persist it before invoking RunStream;
	// the current user turn is appended explicitly by the loop so it is never duplicated.
	if rows[len(rows)-1].Role == "visitor" {
		rows = rows[:len(rows)-1]
	}
	if len(rows) == 0 {
		return nil, nil
	}

	out := make([]sdk.Message, 0, min(len(rows), maxRawHistoryMessages)+1)
	if len(rows) > maxRawHistoryMessages {
		older := rows[:len(rows)-maxRawHistoryMessages]
		recent := rows[len(rows)-maxRawHistoryMessages:]

		var sb strings.Builder
		sb.WriteString("[Earlier conversation summary]\n")
		for _, m := range older {
			text := m.Content
			if r := []rune(text); len(r) > 120 {
				text = string(r[:120]) + "..."
			}
			fmt.Fprintf(&sb, "- %s: %s\n", m.Role, text)
		}
		out = append(out, sdk.SystemMessage(sb.String()))
		rows = recent
	}

	for _, row := range rows {
		if strings.TrimSpace(row.Content) == "" {
			continue
		}
		switch row.Role {
		case "visitor":
			out = append(out, sdk.UserMessage(row.Content))
		case "assistant":
			out = append(out, sdk.AssistantMessage(row.Content))
		case "operator":
			out = append(out, sdk.AssistantMessage("[人工坐席回复] "+row.Content))
		case "system":
			out = append(out, sdk.SystemMessage(row.Content))
		}
	}
	return out, nil
}
