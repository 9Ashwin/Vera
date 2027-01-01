package turn

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// IMAdapter bridges channel.IMManager to the unified turn.Orchestrator without reverse dependencies in boot.
type IMAdapter struct {
	queries      *sqlc.Queries
	convSvc      *conversation.Service
	handoffSvc   *handoff.Service
	attachSvc    *attachments.Service
	orchestrator *Orchestrator
}

var _ channel.IMTurnHandler = (*IMAdapter)(nil)

// NewIMAdapter constructs a channel.IMTurnHandler backed by the unified turn Orchestrator.
func NewIMAdapter(
	queries *sqlc.Queries,
	convSvc *conversation.Service,
	handoffSvc *handoff.Service,
	attachSvc *attachments.Service,
	orchestrator *Orchestrator,
) *IMAdapter {
	return &IMAdapter{
		queries:      queries,
		convSvc:      convSvc,
		handoffSvc:   handoffSvc,
		attachSvc:    attachSvc,
		orchestrator: orchestrator,
	}
}

func (a *IMAdapter) ResolveOrCreateConversation(
	ctx context.Context,
	wsID, channelID uuid.UUID,
	kind, extUserID, displayName, chatID, threadID, sessionMode string,
) (uuid.UUID, uuid.UUID, bool, error) {
	wsPG := pgtype.UUID{Bytes: wsID, Valid: true}
	chPG := pgtype.UUID{Bytes: channelID, Valid: true}
	extUser := cmp.Or(strings.TrimSpace(extUserID), kind+"-user")
	if sessionMode != "thread" {
		chatID = ""
		threadID = ""
	}

	sess, err := a.queries.GetActiveIMChannelSession(ctx, sqlc.GetActiveIMChannelSessionParams{
		ChannelID:      chPG,
		ExternalUserID: extUser,
		ChatID:         chatID,
		ThreadID:       threadID,
	})
	if err == nil {
		convID := uuid.UUID(sess.ConversationID.Bytes)
		conv, cErr := a.convSvc.Get(ctx, wsID, convID)
		if cErr == nil && conv.Status != "resolved" {
			_ = a.queries.TouchIMChannelSession(ctx, sess.ID)
			return convID, uuid.UUID(conv.VisitorID.Bytes), conv.Status == string(conversation.StatusHumanHandling), nil
		}
		_, _ = a.queries.DeactivateIMChannelSession(ctx, sqlc.DeactivateIMChannelSessionParams{
			ChannelID:      chPG,
			ExternalUserID: extUser,
			ChatID:         chatID,
			ThreadID:       threadID,
		})
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, uuid.Nil, false, fmt.Errorf("lookup im channel session: %w", err)
	}

	metaJSON, _ := json.Marshal(map[string]string{
		"channel": kind,
	})
	visitor, err := a.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: wsPG,
		ExternalID:  extUser,
		DisplayName: cmp.Or(strings.TrimSpace(displayName), extUser),
		Metadata:    metaJSON,
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, false, fmt.Errorf("upsert im visitor: %w", err)
	}
	visitorID := uuid.UUID(visitor.ID.Bytes)

	conv, err := a.convSvc.Create(ctx, wsID, visitorID, extUser)
	if err != nil {
		return uuid.Nil, uuid.Nil, false, err
	}
	convID := uuid.UUID(conv.ID.Bytes)
	_ = a.queries.UpdateConversationChannelKind(ctx, sqlc.UpdateConversationChannelKindParams{
		ID:          conv.ID,
		ChannelKind: kind,
	})
	_, err = a.queries.CreateIMChannelSession(ctx, sqlc.CreateIMChannelSessionParams{
		WorkspaceID:    wsPG,
		ChannelID:      chPG,
		Platform:       kind,
		ExternalUserID: extUser,
		ChatID:         chatID,
		ThreadID:       threadID,
		ConversationID: conv.ID,
	})
	if err != nil {
		// If a concurrent first message won the unique active session insert, reuse its conversation.
		if existing, gErr := a.queries.GetActiveIMChannelSession(ctx, sqlc.GetActiveIMChannelSessionParams{
			ChannelID:      chPG,
			ExternalUserID: extUser,
			ChatID:         chatID,
			ThreadID:       threadID,
		}); gErr == nil {
			existingConvID := uuid.UUID(existing.ConversationID.Bytes)
			if eConv, cErr := a.convSvc.Get(ctx, wsID, existingConvID); cErr == nil {
				return existingConvID, uuid.UUID(eConv.VisitorID.Bytes), eConv.Status == string(conversation.StatusHumanHandling), nil
			}
		}
	}
	return convID, visitorID, false, nil
}

func (a *IMAdapter) ClearSession(ctx context.Context, _, channelID uuid.UUID, extUserID, chatID, threadID string) error {
	_, err := a.queries.DeactivateIMChannelSession(ctx, sqlc.DeactivateIMChannelSessionParams{
		ChannelID:      pgtype.UUID{Bytes: channelID, Valid: true},
		ExternalUserID: strings.TrimSpace(extUserID),
		ChatID:         chatID,
		ThreadID:       threadID,
	})
	return err
}

func (a *IMAdapter) StopActiveRun(ctx context.Context, convID uuid.UUID) bool {
	if a.orchestrator == nil {
		return false
	}
	canceled, _ := a.orchestrator.CancelActiveRun(ctx, convID, "im_stop_command")
	return canceled
}

func (a *IMAdapter) EscalateToHuman(ctx context.Context, wsID, convID uuid.UUID, extUserID, reason string) error {
	if a.orchestrator != nil {
		a.orchestrator.CancelActiveRun(ctx, convID, "im_human_command")
	}
	_, err := a.handoffSvc.Escalate(ctx, handoff.EscalateInput{
		WorkspaceID:       wsID,
		ConversationID:    convID,
		Reason:            cmp.Or(strings.TrimSpace(reason), "im_slash_command_human"),
		Intent:            "访客通过 IM 主动请求人工客服",
		VerifiedEntities:  map[string]any{"buyer_external_id": extUserID},
		ActionsTaken:      []string{"im_human_command"},
		SuggestedNextStep: "请坐席通过工作台或 IM 通知介入处理。",
	})
	return err
}

func (a *IMAdapter) RunStream(ctx context.Context, req channel.IMTurnRequest, onDelta func(delta string)) (channel.IMTurnResult, error) {
	msgText := strings.TrimSpace(req.Message.Text)
	if qt := strings.TrimSpace(req.Message.QuotedText); qt != "" {
		msgText = fmt.Sprintf("[引用消息]: %s\n\n%s", qt, msgText)
	}

	if len(req.AttachmentData) > 0 && a.attachSvc != nil {
		isImage := strings.HasPrefix(strings.ToLower(req.AttachmentType), "image/") ||
			strings.EqualFold(req.Message.MsgType, "image")
		if isImage {
			if uploaded, uErr := a.attachSvc.UploadImage(
				ctx, req.WorkspaceID, &req.ConversationID,
				"visitor", req.VisitorID.String(),
				cmp.Or(req.AttachmentName, "im-image.png"), req.AttachmentData, nil,
			); uErr == nil && strings.TrimSpace(uploaded.AnalysisText) != "" {
				msgText += "\n\n【随消息上传的图片解析】" + uploaded.AnalysisText
			}
		} else if name := strings.TrimSpace(req.AttachmentName); name != "" {
			msgText += fmt.Sprintf("\n\n【随消息上传的文件】%s (%d bytes)", name, len(req.AttachmentData))
		}
	}

	msgMeta := map[string]any{
		"channel_kind": req.ChannelKind,
		"channel_id":   req.ChannelID.String(),
	}
	if req.Message.ExternalEventID != "" {
		msgMeta["external_event_id"] = req.Message.ExternalEventID
	}

	var explicitProfileID uuid.UUID
	if parsed, pErr := uuid.Parse(strings.TrimSpace(req.Config.AgentProfileID)); pErr == nil {
		explicitProfileID = parsed
	}

	res, err := a.orchestrator.Execute(ctx, Request{
		WorkspaceID:            req.WorkspaceID,
		ConversationID:         req.ConversationID,
		VisitorID:              req.VisitorID,
		BuyerExternalID:        req.Message.ExternalUserID,
		Content:                msgText,
		ExplicitAgentProfileID: explicitProfileID,
		MessageMetadata:        msgMeta,
		VisitorEventPayloadExtras: map[string]any{
			"channel_kind": req.ChannelKind,
			"timestamp":    time.Now().UnixMilli(),
		},
		AssistantEventPayloadExtras: map[string]any{
			"channel_kind": req.ChannelKind,
		},
		HandoffEntitiesExtras: map[string]any{
			"channel_kind": req.ChannelKind,
			"channel_id":   req.ChannelID.String(),
		},
		HandoffActions: []string{"im_explicit_human_handoff"},
		DebounceMs:     req.DebounceMs,
	}, func(evt assistant.AGUIEvent, _ int64) {
		if tc, ok := evt.(*aguievents.TextMessageContentEvent); ok && tc.Delta != "" && onDelta != nil {
			onDelta(tc.Delta)
		}
	})

	if res.Canceled || res.Superseded {
		return channel.IMTurnResult{Superseded: true}, nil
	}
	if res.RoutedToOperator {
		return channel.IMTurnResult{RoutedToOperator: true}, nil
	}
	replyText := strings.TrimSpace(res.Reply)
	if res.HandoffCreated && replyText == "" {
		if strings.HasPrefix(strings.ToLower(req.Config.Locale), "en") {
			replyText = "Transferred to human support. An agent will respond shortly."
		} else {
			replyText = "已为您转接人工客服，坐席收到通知后会尽快回复您。"
		}
	}
	if err != nil {
		return channel.IMTurnResult{Reply: replyText}, err
	}
	return channel.IMTurnResult{Reply: replyText, TransferToHuman: res.HandoffCreated}, nil
}
