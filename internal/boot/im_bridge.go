package boot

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
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type imTurnBridge struct {
	queries     *sqlc.Queries
	convSvc     *conversation.Service
	engine      *assistant.Engine
	handoffSvc  *handoff.Service
	attachSvc   *attachments.Service
	opsProSvc   *opspro.Service
	settingsSvc *settings.Service
	memorySvc   *memory.Service
	broker      *realtime.Broker
	runRegistry *realtime.RunRegistry
}

var _ channel.IMTurnHandler = (*imTurnBridge)(nil)

func (b *imTurnBridge) ResolveOrCreateConversation(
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

	sess, err := b.queries.GetActiveIMChannelSession(ctx, sqlc.GetActiveIMChannelSessionParams{
		ChannelID:      chPG,
		ExternalUserID: extUser,
		ChatID:         chatID,
		ThreadID:       threadID,
	})
	if err == nil {
		convID := uuid.UUID(sess.ConversationID.Bytes)
		conv, cErr := b.convSvc.Get(ctx, wsID, convID)
		if cErr == nil && conv.Status != "resolved" {
			_ = b.queries.TouchIMChannelSession(ctx, sess.ID)
			return convID, uuid.UUID(conv.VisitorID.Bytes), conv.Status == string(conversation.StatusHumanHandling), nil
		}
		_, _ = b.queries.DeactivateIMChannelSession(ctx, sqlc.DeactivateIMChannelSessionParams{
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
	visitor, err := b.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: wsPG,
		ExternalID:  extUser,
		DisplayName: cmp.Or(strings.TrimSpace(displayName), extUser),
		Metadata:    metaJSON,
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, false, fmt.Errorf("upsert im visitor: %w", err)
	}
	visitorID := uuid.UUID(visitor.ID.Bytes)

	conv, err := b.convSvc.Create(ctx, wsID, visitorID, extUser)
	if err != nil {
		return uuid.Nil, uuid.Nil, false, err
	}
	convID := uuid.UUID(conv.ID.Bytes)
	_ = b.queries.UpdateConversationChannelKind(ctx, sqlc.UpdateConversationChannelKindParams{
		ID:          conv.ID,
		ChannelKind: kind,
	})
	_, err = b.queries.CreateIMChannelSession(ctx, sqlc.CreateIMChannelSessionParams{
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
		if existing, gErr := b.queries.GetActiveIMChannelSession(ctx, sqlc.GetActiveIMChannelSessionParams{
			ChannelID:      chPG,
			ExternalUserID: extUser,
			ChatID:         chatID,
			ThreadID:       threadID,
		}); gErr == nil {
			existingConvID := uuid.UUID(existing.ConversationID.Bytes)
			if eConv, cErr := b.convSvc.Get(ctx, wsID, existingConvID); cErr == nil {
				return existingConvID, uuid.UUID(eConv.VisitorID.Bytes), eConv.Status == string(conversation.StatusHumanHandling), nil
			}
		}
	}
	return convID, visitorID, false, nil
}

func (b *imTurnBridge) ClearSession(ctx context.Context, _, channelID uuid.UUID, extUserID, chatID, threadID string) error {
	_, err := b.queries.DeactivateIMChannelSession(ctx, sqlc.DeactivateIMChannelSessionParams{
		ChannelID:      pgtype.UUID{Bytes: channelID, Valid: true},
		ExternalUserID: strings.TrimSpace(extUserID),
		ChatID:         chatID,
		ThreadID:       threadID,
	})
	return err
}

func (b *imTurnBridge) StopActiveRun(ctx context.Context, convID uuid.UUID) bool {
	if b.runRegistry == nil {
		return false
	}
	canceled, _ := b.runRegistry.Cancel(ctx, convID, "im_stop_command")
	return canceled
}

func (b *imTurnBridge) EscalateToHuman(ctx context.Context, wsID, convID uuid.UUID, extUserID, reason string) error {
	if b.runRegistry != nil {
		b.runRegistry.Cancel(ctx, convID, "im_human_command")
	}
	_, err := b.handoffSvc.Escalate(ctx, handoff.EscalateInput{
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

func (b *imTurnBridge) RunStream(ctx context.Context, req channel.IMTurnRequest, onDelta func(delta string)) (channel.IMTurnResult, error) {
	msgText := strings.TrimSpace(req.Message.Text)
	if qt := strings.TrimSpace(req.Message.QuotedText); qt != "" {
		msgText = fmt.Sprintf("[引用消息]: %s\n\n%s", qt, msgText)
	}

	if len(req.AttachmentData) > 0 && b.attachSvc != nil {
		isImage := strings.HasPrefix(strings.ToLower(req.AttachmentType), "image/") ||
			strings.EqualFold(req.Message.MsgType, "image")
		if isImage {
			if uploaded, uErr := b.attachSvc.UploadImage(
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
	if _, err := b.convSvc.AppendMessage(ctx, req.WorkspaceID, req.ConversationID, "visitor", req.VisitorID.String(), msgText, msgMeta); err != nil {
		return channel.IMTurnResult{}, err
	}
	var resolvedProfile *opspro.AgentProfile
	if profID, pErr := uuid.Parse(strings.TrimSpace(req.Config.AgentProfileID)); pErr == nil && b.opsProSvc != nil {
		if profile, prErr := b.opsProSvc.ResolveAgentProfileByID(ctx, req.WorkspaceID, profID); prErr == nil && profile != nil {
			resolvedProfile = profile
		}
	}
	profileMemoryEnabled := resolvedProfile == nil || resolvedProfile.MemoryEnabled
	if b.memorySvc != nil {
		go b.memorySvc.OnVisitorMessage(context.Background(), req.WorkspaceID, req.ConversationID, req.VisitorID, msgText, profileMemoryEnabled)
	}
	if b.broker != nil {
		_ = b.broker.PublishWorkspace(ctx, req.WorkspaceID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: req.ConversationID.String(),
			Payload: map[string]any{
				"channel_kind": req.ChannelKind,
				"content":      msgText,
			},
		})
	}

	runID := uuid.NewString()
	if b.runRegistry != nil {
		b.runRegistry.Cancel(ctx, req.ConversationID, "superseded_by_new_message")
	}
	if b.broker != nil {
		lockToken := uuid.NewString()
		acquired, err := b.tryAcquireConvLock(ctx, req.ConversationID, lockToken, 60*time.Second)
		if err == nil && !acquired {
			return channel.IMTurnResult{Superseded: true}, nil
		}
		if err == nil && acquired {
			defer func() {
				relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = b.broker.ReleaseConvLock(relCtx, req.ConversationID, lockToken)
			}()
		}
	}

	runCtx := ctx
	if b.runRegistry != nil {
		var cleanup func()
		runCtx, cleanup = b.runRegistry.Register(ctx, req.ConversationID, runID)
		defer cleanup()
	}

	if req.DebounceMs > 0 {
		timer := time.NewTimer(time.Duration(req.DebounceMs) * time.Millisecond)
		select {
		case <-runCtx.Done():
			timer.Stop()
			return channel.IMTurnResult{Superseded: true}, nil
		case <-timer.C:
		}
	}

	var instructions string
	if b.settingsSvc != nil {
		if wsCfg, err := b.settingsSvc.Get(runCtx, req.WorkspaceID); err == nil && strings.TrimSpace(wsCfg.SystemPrompt) != "" {
			instructions = wsCfg.SystemPrompt
		}
	}
	var allowedTools []string
	if resolvedProfile != nil {
		if strings.TrimSpace(resolvedProfile.SystemPrompt) != "" {
			if instructions != "" {
				instructions += "\n\n[Active Agent Profile: " + resolvedProfile.Name + "]\n" + resolvedProfile.SystemPrompt
			} else {
				instructions = resolvedProfile.SystemPrompt
			}
		}
		if len(resolvedProfile.AllowedTools) > 0 {
			allowedTools = resolvedProfile.AllowedTools
		}
	}
	var kbCategories []string
	var profileSlug string
	if resolvedProfile != nil {
		kbCategories = resolvedProfile.KBCategories
		profileSlug = resolvedProfile.Slug
	}

	var reply strings.Builder
	for evt, sErr := range b.engine.RunStream(runCtx, assistant.RunInput{
		WorkspaceID:      req.WorkspaceID,
		ConversationID:   req.ConversationID,
		VisitorID:        req.VisitorID,
		BuyerExternalID:  req.Message.ExternalUserID,
		UserMessage:      msgText,
		AllowedTools:     allowedTools,
		KBCategories:     kbCategories,
		AgentProfileSlug: profileSlug,
		Instructions:     instructions,
		MemoryEnabled:    &profileMemoryEnabled,
	}) {
		if _, canceled := realtime.CancelReason(context.Cause(runCtx)); canceled {
			return channel.IMTurnResult{Superseded: true}, nil
		}
		if evt.Type == "TEXT_MESSAGE_CONTENT" && evt.Delta != "" {
			reply.WriteString(evt.Delta)
			if onDelta != nil {
				onDelta(evt.Delta)
			}
		}
		if sErr != nil {
			return channel.IMTurnResult{Reply: strings.TrimSpace(reply.String())}, sErr
		}
	}

	if _, canceled := realtime.CancelReason(context.Cause(runCtx)); canceled {
		return channel.IMTurnResult{Superseded: true}, nil
	}
	replyText := strings.TrimSpace(reply.String())
	if b.broker != nil && replyText != "" {
		pubCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = b.broker.PublishWorkspace(pubCtx, req.WorkspaceID, realtime.Event{
			Type:           "ASSISTANT_MESSAGE",
			ConversationID: req.ConversationID.String(),
			Payload: map[string]any{
				"role":         "assistant",
				"channel_kind": req.ChannelKind,
				"run_id":       runID,
				"timestamp":    time.Now().UnixMilli(),
			},
		})
		cancel()
	}
	return channel.IMTurnResult{Reply: replyText}, nil
}

func (b *imTurnBridge) tryAcquireConvLock(ctx context.Context, convID uuid.UUID, lockToken string, ttl time.Duration) (bool, error) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		acquired, err := b.broker.AcquireConvLock(ctx, convID, lockToken, ttl)
		if err != nil || acquired {
			return acquired, err
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(75 * time.Millisecond):
		}
	}
}
