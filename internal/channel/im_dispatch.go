package channel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func (m *IMManager) enqueueInbound(
	ctx context.Context, ch sqlc.Channel, cfg ChannelConfig, msg InboundMessage,
	sender ReplySender, streamer StreamSender, dl FileDownloader, allowOutbox bool,
) {
	m.enqueueInboundJob(ctx, ch, cfg, msg, sender, streamer, dl, allowOutbox, false)
}

func (m *IMManager) enqueueInboundJob(
	ctx context.Context, ch sqlc.Channel, cfg ChannelConfig, msg InboundMessage,
	sender ReplySender, streamer StreamSender, dl FileDownloader, allowOutbox, skipDedup bool,
) {
	chID := uuid.UUID(ch.ID.Bytes)
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)

	if !skipDedup && m.dedup != nil && strings.TrimSpace(msg.ExternalEventID) != "" {
		isNew, err := m.dedup.CheckAndRecord(ctx, ch.ID, msg.ExternalEventID)
		if err != nil {
			m.logger.Warn("im inbound dedup failed", "channel_id", chID, "error", err)
			return
		}
		if !isNew {
			return
		}
	}

	if !LooksLikeCommand(msg.Text) && !m.allowUserRateLimit(ctx, chID, msg.ExternalUserID) {
		target := buildIMOutboundTarget(cfg, msg)
		target.Text = "您的消息发送过于频繁，请稍后再试。"
		if strings.HasPrefix(strings.ToLower(cfg.Locale), "en") {
			target.Text = "You are sending messages too fast. Please wait a moment and try again."
		}
		m.sendReply(context.Background(), ch, uuid.Nil, cfg, sender, allowOutbox, target)
		return
	}

	job := imQueuedJob{
		ch:          ch,
		cfg:         cfg,
		msg:         msg,
		sender:      sender,
		allowOutbox: allowOutbox,
		streamer:    streamer,
		dl:          dl,
		session:     buildSessionScope(cfg, msg),
		wsID:        wsID,
		channelID:   chID,
	}

	select {
	case m.jobQueue <- job:
	default:
		m.logger.Warn("im job queue saturated; dropping inbound message", "channel_id", chID, "user_id", msg.ExternalUserID)
		target := buildIMOutboundTarget(cfg, msg)
		target.Text = "当前排队咨询人数较多，请稍后重试或输入 /human 联系人工客服。"
		if strings.HasPrefix(strings.ToLower(cfg.Locale), "en") {
			target.Text = "Service queue is currently busy. Please retry shortly or type /human for an agent."
		}
		m.sendReply(context.Background(), ch, uuid.Nil, cfg, sender, allowOutbox, target)
	}
}

func (m *IMManager) allowUserRateLimit(ctx context.Context, channelID uuid.UUID, extUserID string) bool {
	key := fmt.Sprintf("vera:im:rl:%s:%s", channelID.String(), strings.TrimSpace(extUserID))
	return m.rateLimiter.Allow(ctx, key, imRateLimitCount, imRateLimitWindow)
}

func (m *IMManager) runWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-m.jobQueue:
			turnCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			m.processJob(turnCtx, job)
			cancel()
		}
	}
}

// HandleWebhookMessage executes an inbound webhook message through the unified IM conversation,
// slash-command, attachment, debounce/preemption, and durable outbox pipeline.
func (m *IMManager) HandleWebhookMessage(
	ctx context.Context,
	ch sqlc.Channel,
	cfg ChannelConfig,
	msg InboundMessage,
	onDelta func(string),
) (WebhookTurnResult, error) {
	if m.handler == nil {
		return WebhookTurnResult{}, errors.New("im turn handler not configured")
	}
	chID := uuid.UUID(ch.ID.Bytes)
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	if m.queries != nil {
		_ = m.queries.TouchChannelEvent(ctx, ch.ID)
	}

	scope := buildSessionScope(cfg, msg)
	isEN := strings.HasPrefix(strings.ToLower(cfg.Locale), "en")
	extID := cmp.Or(strings.TrimSpace(msg.ExternalUserID), ch.Kind+"-user")
	msg.ExternalUserID = extID

	// An inline stream is the delivery path. Queue a callback only when explicitly configured.
	queueReply := onDelta == nil && (ch.Kind != TypeQiyu || cfg.WebhookURL != "")
	if cmd, _, ok := ParseCommand(msg.Text); ok {
		reply, convID := m.executeSlashCommand(ctx, wsID, ch, cfg, scope, msg, cmd, isEN)
		var obID string
		if queueReply && reply != "" {
			outMsg := buildIMOutboundTarget(cfg, msg)
			outMsg.Text = reply
			outMsg.ContentType = "text"
			obID = m.enqueueOutboxReply(ctx, ch, convID, outMsg)
		}
		return WebhookTurnResult{
			ConversationID: convID.String(),
			Reply:          reply,
			OutboxID:       obID,
		}, nil
	}

	displayName := cmp.Or(strings.TrimSpace(msg.ExternalUserName), ch.Kind+" "+extID)
	convID, visitorID, _, err := m.handler.ResolveOrCreateConversation(
		ctx, wsID, chID, ch.Kind, extID, displayName,
		scope.chatID, scope.threadID, scope.sessionMode,
	)
	if err != nil {
		return WebhookTurnResult{}, err
	}

	var dl FileDownloader
	if adapter, ok := m.registry.Get(ch.Kind); ok {
		dl, _ = adapter.(FileDownloader)
	}
	attachData, attachName, attachType := m.downloadAttachmentIfAny(ctx, dl, chID, cfg, msg)

	res, rErr := m.handler.RunStream(ctx, IMTurnRequest{
		WorkspaceID:    wsID,
		ChannelID:      chID,
		ChannelKind:    ch.Kind,
		Config:         cfg,
		Message:        msg,
		AttachmentData: attachData,
		AttachmentName: attachName,
		AttachmentType: attachType,
		ConversationID: convID,
		VisitorID:      visitorID,
		DebounceMs:     extractDebounceMs(cfg),
	}, onDelta)
	if res.RoutedToOperator {
		return WebhookTurnResult{
			ConversationID:   convID.String(),
			RoutedToOperator: true,
		}, nil
	}
	if res.Superseded {
		return WebhookTurnResult{
			ConversationID: convID.String(),
			Superseded:     true,
		}, nil
	}
	if rErr != nil && ch.Kind == TypeQiyu {
		return WebhookTurnResult{}, rErr
	}
	if rErr != nil && strings.TrimSpace(res.Reply) == "" {
		m.logger.Warn("im webhook run error", "channel_id", chID, "conversation_id", convID, "error", rErr)
	}

	replyText := strings.TrimSpace(res.Reply)
	var outboxID string
	if queueReply && replyText != "" {
		metadata := map[string]any{"conversation_id": convID.String()}
		if ch.Kind == TypeQiyu && res.TransferToHuman {
			metadata["transfer_to_human"] = true
		}
		outboxID = m.enqueueOutboxReply(ctx, ch, convID, OutboundMessage{
			ExternalUserID: extID,
			Text:           replyText,
			ContentType:    "text",
			ReplyToEventID: cmp.Or(strings.TrimSpace(msg.MessageID), strings.TrimSpace(msg.ExternalEventID)),
			Metadata:       metadata,
		})
	}
	return WebhookTurnResult{
		ConversationID:  convID.String(),
		Reply:           replyText,
		OutboxID:        outboxID,
		TransferToHuman: res.TransferToHuman,
	}, nil
}

func (m *IMManager) processJob(ctx context.Context, job imQueuedJob) {
	if m.handler == nil {
		return
	}
	if m.queries != nil {
		_ = m.queries.TouchChannelEvent(ctx, job.ch.ID)
	}

	target := buildIMOutboundTarget(job.cfg, job.msg)
	isEN := strings.HasPrefix(strings.ToLower(job.cfg.Locale), "en")

	if cmd, _, ok := ParseCommand(job.msg.Text); ok {
		reply, convID := m.executeSlashCommand(ctx, job.wsID, job.ch, job.cfg, job.session, job.msg, cmd, isEN)
		target.Text = reply
		m.sendReply(ctx, job.ch, convID, job.cfg, job.sender, job.allowOutbox, target)
		return
	}

	displayName := cmp.Or(strings.TrimSpace(job.msg.ExternalUserName), job.ch.Kind+" "+job.msg.ExternalUserID)
	convID, visitorID, isHumanHandling, err := m.handler.ResolveOrCreateConversation(
		ctx, job.wsID, job.channelID, job.ch.Kind,
		job.msg.ExternalUserID, displayName,
		job.session.chatID, job.session.threadID, job.session.sessionMode,
	)
	if err != nil {
		m.logger.Error("im resolve conversation failed", "channel_id", job.channelID, "error", err)
		return
	}

	attachData, attachName, attachType := m.downloadAttachmentIfAny(ctx, job.dl, job.channelID, job.cfg, job.msg)
	req := IMTurnRequest{
		WorkspaceID:    job.wsID,
		ChannelID:      job.channelID,
		ChannelKind:    job.ch.Kind,
		Config:         job.cfg,
		Message:        job.msg,
		AttachmentData: attachData,
		AttachmentName: attachName,
		AttachmentType: attachType,
		ConversationID: convID,
		VisitorID:      visitorID,
		DebounceMs:     extractDebounceMs(job.cfg),
	}

	if !isHumanHandling && job.cfg.OutputMode != "full" && job.streamer != nil {
		streamID, sErr := job.streamer.StartStream(ctx, job.cfg, target)
		if sErr == nil && streamID != "" {
			var acc strings.Builder
			var mu sync.Mutex
			lastFlush := time.Now().Add(-imStreamFlushEvery)

			res, rErr := m.handler.RunStream(ctx, req, func(delta string) {
				if delta == "" {
					return
				}
				mu.Lock()
				acc.WriteString(delta)
				shouldFlush := time.Since(lastFlush) >= imStreamFlushEvery
				snapshot := acc.String()
				if shouldFlush {
					lastFlush = time.Now()
				}
				mu.Unlock()
				if shouldFlush && strings.TrimSpace(snapshot) != "" {
					_ = job.streamer.SendStreamChunk(ctx, job.cfg, target, streamID, snapshot)
				}
			})
			if res.Superseded || res.RoutedToOperator {
				return
			}

			finalText := strings.TrimSpace(res.Reply)
			if finalText == "" {
				mu.Lock()
				finalText = strings.TrimSpace(acc.String())
				mu.Unlock()
			}
			if rErr != nil && finalText == "" {
				finalText = "抱歉，处理您的请求时遇到异常，请稍后再试。"
				if isEN {
					finalText = "Sorry, something went wrong processing your request. Please try again later."
				}
			}
			if finalText == "" {
				return
			}
			if eErr := job.streamer.EndStream(ctx, job.cfg, target, streamID, finalText); eErr != nil {
				target.Text = finalText
				m.sendReply(ctx, job.ch, convID, job.cfg, job.sender, job.allowOutbox, target)
			}
			return
		}
	}

	res, rErr := m.handler.RunStream(ctx, req, nil)
	if res.Superseded || res.RoutedToOperator {
		return
	}
	reply := strings.TrimSpace(res.Reply)
	if rErr != nil && reply == "" {
		reply = "抱歉，处理您的请求时遇到异常，请稍后再试。"
		if isEN {
			reply = "Sorry, something went wrong processing your request. Please try again later."
		}
	}
	if reply == "" {
		return
	}
	target.Text = reply
	m.sendReply(ctx, job.ch, convID, job.cfg, job.sender, job.allowOutbox, target)
}

func (m *IMManager) downloadAttachmentIfAny(
	ctx context.Context,
	dl FileDownloader,
	channelID uuid.UUID,
	cfg ChannelConfig,
	msg InboundMessage,
) ([]byte, string, string) {
	if dl == nil || (msg.FileKey == "" && (msg.Extra == nil || msg.Extra["file_url"] == "")) {
		return nil, "", ""
	}
	data, name, ct, err := dl.DownloadFile(ctx, cfg, msg)
	if err != nil {
		m.logger.Warn("im attachment download failed", "channel_id", channelID, "error", err)
		return nil, "", ""
	}
	if len(data) == 0 {
		return nil, "", ""
	}
	return data, name, ct
}

func (m *IMManager) executeSlashCommand(
	ctx context.Context,
	wsID uuid.UUID,
	ch sqlc.Channel,
	cfg ChannelConfig,
	scope imSessionScope,
	msg InboundMessage,
	cmd string,
	isEN bool,
) (string, uuid.UUID) {
	chID := uuid.UUID(ch.ID.Bytes)
	switch cmd {
	case CmdHelp:
		return CommandHelpText(cfg.Locale), uuid.Nil
	case CmdInfo:
		modeLabel := cmp.Or(cfg.Mode, "webhook")
		sessionLabel := cmp.Or(cfg.SessionMode, "user")
		outLabel := cmp.Or(cfg.OutputMode, "stream")
		if isEN {
			return fmt.Sprintf("Channel: %s (%s)\nMode: %s | Output: %s | Session scope: %s\nUser: %s",
				ch.Name, ch.Kind, modeLabel, outLabel, sessionLabel, msg.ExternalUserID), uuid.Nil
		}
		return fmt.Sprintf("当前渠道：%s（%s）\n接入模式：%s ｜ 输出：%s ｜ 会话粒度：%s\n用户标识：%s",
			ch.Name, ch.Kind, modeLabel, outLabel, sessionLabel, msg.ExternalUserID), uuid.Nil
	case CmdClear:
		if err := m.handler.ClearSession(ctx, wsID, chID, msg.ExternalUserID, scope.chatID, scope.threadID); err != nil {
			if isEN {
				return "Failed to reset session. Please try again later.", uuid.Nil
			}
			return "重置会话失败，请稍后重试。", uuid.Nil
		}
		if isEN {
			return "Started a fresh conversation context.", uuid.Nil
		}
		return "已开启新对话上下文，之前的对话不会影响接下来的提问。", uuid.Nil
	case CmdStop:
		convID, _, _, err := m.handler.ResolveOrCreateConversation(
			ctx, wsID, chID, ch.Kind,
			msg.ExternalUserID, msg.ExternalUserName,
			scope.chatID, scope.threadID, scope.sessionMode,
		)
		stopped := err == nil && m.handler.StopActiveRun(ctx, convID)
		if stopped {
			if isEN {
				return "Stopped the current response.", convID
			}
			return "已停止当前生成。", convID
		}
		if isEN {
			return "No active response is currently running.", convID
		}
		return "当前没有正在进行中的回复。", convID
	case CmdHuman:
		convID, _, _, err := m.handler.ResolveOrCreateConversation(
			ctx, wsID, chID, ch.Kind,
			msg.ExternalUserID, msg.ExternalUserName,
			scope.chatID, scope.threadID, scope.sessionMode,
		)
		if err == nil {
			err = m.handler.EscalateToHuman(ctx, wsID, convID, msg.ExternalUserID, "im_slash_command_human")
		}
		if err != nil {
			if isEN {
				return "Failed to escalate to a human agent. Please try again.", convID
			}
			return "转接人工客服失败，请稍后再试。", convID
		}
		if isEN {
			return "Transferred to human support. An agent will respond shortly.", convID
		}
		return "已为您转接人工客服，坐席收到通知后会尽快回复您。", convID
	default:
		return "", uuid.Nil
	}
}

func (m *IMManager) sendReply(
	ctx context.Context,
	ch sqlc.Channel,
	convID uuid.UUID,
	cfg ChannelConfig,
	sender ReplySender,
	allowOutbox bool,
	msg OutboundMessage,
) {
	chID := uuid.UUID(ch.ID.Bytes)
	if sender != nil {
		if err := sender.Send(ctx, cfg, msg); err == nil {
			return
		} else if IsNonRetryable(err) {
			m.logger.Warn("im permanent send error", "channel_id", chID, "error", err)
			return
		}
	}
	if !allowOutbox {
		return
	}
	m.enqueueOutboxReply(ctx, ch, convID, msg)
}

func (m *IMManager) enqueueOutboxReply(ctx context.Context, ch sqlc.Channel, convID uuid.UUID, msg OutboundMessage) string {
	if m.outbox == nil || strings.TrimSpace(msg.Text) == "" {
		return ""
	}
	payload, pErr := MarshalOutboundPayload(msg)
	if pErr != nil {
		return ""
	}
	chID := uuid.UUID(ch.ID.Bytes)
	convPGID := pgtype.UUID{Bytes: convID, Valid: convID != uuid.Nil}
	idem := fmt.Sprintf("im:%s:%s:%s", chID.String(), convID.String(), cmp.Or(strings.TrimSpace(msg.ReplyToEventID), randomHex(8)))
	obRow, _, err := m.outbox.Enqueue(ctx, EnqueueInput{
		WorkspaceID:    ch.WorkspaceID,
		ChannelID:      ch.ID,
		ConversationID: convPGID,
		ChannelType:    NormalizeChannelType(ch.Kind),
		ExternalUserID: msg.ExternalUserID,
		IdempotencyKey: idem,
		Payload:        payload,
	})
	if err == nil && obRow.ID.Valid {
		return uuid.UUID(obRow.ID.Bytes).String()
	}
	return ""
}

func buildSessionScope(cfg ChannelConfig, msg InboundMessage) imSessionScope {
	sessionMode := cmp.Or(cfg.SessionMode, "user")
	var chatID, threadID string
	if sessionMode == "thread" {
		chatID = strings.TrimSpace(msg.ChatID)
		threadID = cmp.Or(strings.TrimSpace(msg.ThreadID), strings.TrimSpace(msg.RootID), strings.TrimSpace(msg.MessageID))
	}
	return imSessionScope{chatID: chatID, threadID: threadID, sessionMode: sessionMode}
}

func extractDebounceMs(cfg ChannelConfig) int {
	if cfg.Extra == nil {
		return 0
	}
	n := parseInt64Any(cfg.Extra["debounce_ms"])
	if n <= 0 {
		return 0
	}
	return int(min(n, 5000))
}

func buildIMOutboundTarget(cfg ChannelConfig, msg InboundMessage) OutboundMessage {
	meta := map[string]any{}
	targetID := strings.TrimSpace(msg.ExternalUserID)
	receiveType := "open_id"
	if strings.TrimSpace(msg.ChatID) != "" && strings.EqualFold(strings.TrimSpace(msg.ChatType), "group") {
		targetID = strings.TrimSpace(msg.ChatID)
		receiveType = "chat_id"
	} else if strings.TrimSpace(msg.ChatID) != "" && (msg.ChannelType == TypeFeishu || msg.ChannelType == TypeLark) {
		// Direct or thread-scoped Feishu message can fall back to chat_id cleanly.
		meta["chat_id"] = strings.TrimSpace(msg.ChatID)
	}
	meta["receive_id_type"] = receiveType
	if msg.MessageID != "" {
		meta["message_id"] = msg.MessageID
	}
	if msg.ThreadID != "" {
		meta["thread_id"] = msg.ThreadID
	}
	if cfg.SessionMode == "thread" {
		meta["reply_in_thread"] = true
	}
	if kfID := cmp.Or(msg.Extra["open_kfid"], strings.TrimSpace(cfg.OpenKfID)); kfID != "" {
		meta["open_kfid"] = kfID
	}
	replyID := cmp.Or(strings.TrimSpace(msg.MessageID), strings.TrimSpace(msg.ExternalEventID))
	if msg.Extra != nil && msg.Extra["req_id"] != "" {
		meta["req_id"] = msg.Extra["req_id"]
		replyID = msg.Extra["req_id"]
	}
	return OutboundMessage{
		ExternalUserID: targetID,
		ReplyToEventID: replyID,
		Metadata:       meta,
	}
}
