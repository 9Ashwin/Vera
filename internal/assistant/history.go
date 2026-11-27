package assistant

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/relaydesk/internal/conversation"
	"github.com/google/uuid"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/message"
)

const maxRawHistoryMessages = 20

// NewPGHistoryProvider creates a MAF HistoryProvider backed by PostgreSQL conversation messages.
// It applies sliding-window compaction when message count exceeds maxRawHistoryMessages,
// summarizing earlier turns while preserving verified state and recent messages verbatim.
func NewPGHistoryProvider(convSvc *conversation.Service, workspaceID, convID uuid.UUID) agent.HistoryProvider {
	return agent.NewHistoryProvider(agent.HistoryProviderConfig{
		SourceID: "relaydesk-pg-history",
		Provide: func(ctx context.Context, _ agent.InvokingContext) ([]*message.Message, error) {
			rows, err := convSvc.ListMessages(ctx, workspaceID, convID)
			if err != nil {
				return nil, fmt.Errorf("load pg history: %w", err)
			}
			if len(rows) == 0 {
				return nil, nil
			}

			// Exclude the very last visitor message if it matches the current request being passed into Run.
			// Callers persist the visitor message before invoking Run; we skip the trailing visitor message
			// here so it is not duplicated in the prompt.
			if len(rows) > 0 && rows[len(rows)-1].Role == "visitor" {
				rows = rows[:len(rows)-1]
			}
			if len(rows) == 0 {
				return nil, nil
			}

			var out []*message.Message
			if len(rows) > maxRawHistoryMessages {
				older := rows[:len(rows)-maxRawHistoryMessages]
				recent := rows[len(rows)-maxRawHistoryMessages:]

				var sb strings.Builder
				sb.WriteString("[Earlier conversation summary]\n")
				for _, m := range older {
					text := m.Content
					if len(text) > 120 {
						text = text[:120] + "..."
					}
					fmt.Fprintf(&sb, "- %s: %s\n", m.Role, text)
				}
				out = append(out, newRoleMessage(message.RoleSystem, sb.String()))
				rows = recent
			}

			for _, row := range rows {
				if strings.TrimSpace(row.Content) == "" {
					continue
				}
				switch row.Role {
				case "visitor":
					out = append(out, newRoleMessage(message.RoleUser, row.Content))
				case "assistant":
					out = append(out, newRoleMessage(message.RoleAssistant, row.Content))
				case "operator":
					out = append(out, newRoleMessage(message.RoleAssistant, "[人工坐席回复] "+row.Content))
				case "system":
					out = append(out, newRoleMessage(message.RoleSystem, row.Content))
				}
			}
			return out, nil
		},
		Store: func(_ context.Context, _ agent.InvokedContext) error {
			// Durable message persistence is handled explicitly by Engine around each run/turn
			// so partial outputs, approvals, and tool metadata stay transactional with conversation state.
			return nil
		},
	})
}

func newRoleMessage(role message.Role, text string) *message.Message {
	m := message.NewText(text)
	m.Role = role
	return m
}
