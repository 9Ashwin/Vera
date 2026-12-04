package channel

import (
	"cmp"
	"context"
	"strings"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// PushOperatorReply forwards a public Desk operator reply back to the originating
// IM visitor conversation when the conversation is backed by a non-web channel.
func (m *IMManager) PushOperatorReply(
	ctx context.Context,
	workspaceID, convID uuid.UUID,
	operatorName, content string,
) {
	text := strings.TrimSpace(content)
	if text == "" || m == nil || m.queries == nil || m.registry == nil {
		return
	}

	row, err := m.queries.GetConversationIMContext(ctx, sqlc.GetConversationIMContextParams{
		ID:          pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil || !row.ChannelID.Valid {
		return
	}

	kind := NormalizeChannelType(row.SourceChannelKind)
	if kind == "" || kind == "web" || kind == "web_widget" {
		return
	}

	adapter, ok := m.registry.Get(kind)
	if !ok {
		return
	}

	extUserID := cmp.Or(strings.TrimSpace(row.ImExternalUserID), strings.TrimSpace(row.VisitorExternalID))
	chatID := strings.TrimSpace(row.ImChatID)
	if extUserID == "" && chatID == "" {
		return
	}

	cfg, err := ParseChannelConfig(row.SourceChannelConfig)
	if err != nil {
		m.logger.Warn("parse channel config for operator push failed", "conversation_id", convID, "error", err)
		return
	}
	ch := sqlc.Channel{
		ID:          row.ChannelID,
		WorkspaceID: row.WorkspaceID,
		Kind:        row.SourceChannelKind,
		Config:      row.SourceChannelConfig,
	}
	meta := map[string]any{
		"conversation_id": convID.String(),
		"operator_name":   strings.TrimSpace(operatorName),
	}
	if chatID != "" {
		meta["chat_id"] = chatID
	}
	if kind == TypeWeComKF && strings.TrimSpace(cfg.OpenKfID) != "" {
		meta["open_kfid"] = strings.TrimSpace(cfg.OpenKfID)
	}
	if threadID := strings.TrimSpace(row.ImThreadID); threadID != "" {
		meta["thread_id"] = threadID
	}

	msg := OutboundMessage{
		ExternalUserID: extUserID,
		Text:           text,
		ContentType:    "text",
		Metadata:       meta,
	}

	m.sendReply(ctx, ch, convID, cfg, adapter, true, msg)
	m.logger.Info("pushed operator reply to im channel",
		"channel_kind", kind,
		"conversation_id", convID,
		"operator", strings.TrimSpace(operatorName),
	)
}
