package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/assistant"
	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/conversation"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/9Ashwin/relaydesk/internal/handoff"
	"github.com/9Ashwin/relaydesk/internal/memory"
	"github.com/9Ashwin/relaydesk/internal/realtime"
	"github.com/9Ashwin/relaydesk/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ChatHandler serves Visitor and Operator conversation endpoints plus AG-UI SSE streaming.
type ChatHandler struct {
	convSvc     *conversation.Service
	engine      *assistant.Engine
	handoffSvc  *handoff.Service
	broker      *realtime.Broker
	memorySvc   *memory.Service
	settingsSvc *settings.Service
	queries     *sqlc.Queries
}

func NewChatHandler(convSvc *conversation.Service, engine *assistant.Engine, handoffSvc *handoff.Service, broker *realtime.Broker) *ChatHandler {
	return &ChatHandler{
		convSvc:    convSvc,
		engine:     engine,
		handoffSvc: handoffSvc,
		broker:     broker,
	}
}

// ConfigurePhase4 wires optional Phase 4 services (long-term memory, workspace settings, channel kind tagging).
func (h *ChatHandler) ConfigurePhase4(memSvc *memory.Service, setSvc *settings.Service, queries *sqlc.Queries) {
	h.memorySvc = memSvc
	h.settingsSvc = setSvc
	h.queries = queries
}

func (h *ChatHandler) CreateVisitorConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		ChannelKind string `json:"channel_kind"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	conv, err := h.convSvc.Create(r.Context(), p.WorkspaceID, p.SubjectID, p.ExternalID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if req.ChannelKind != "" && h.queries != nil {
		_ = h.queries.UpdateConversationChannelKind(r.Context(), sqlc.UpdateConversationChannelKindParams{
			ID:          conv.ID,
			ChannelKind: req.ChannelKind,
		})
	}
	writeJSON(w, http.StatusCreated, conv)
}

func (h *ChatHandler) ListVisitorConversations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.convSvc.ListByVisitor(r.Context(), p.WorkspaceID, p.SubjectID, 30)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": rows})
}

func (h *ChatHandler) ListVisitorMessages(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	allMsgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	visible := make([]any, 0, len(allMsgs))
	for _, m := range allMsgs {
		var meta map[string]any
		_ = json.Unmarshal(m.Metadata, &meta)
		if meta["visibility"] == "internal" {
			continue
		}
		visible = append(visible, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conv, "messages": visible})
}

// RequestHumanHandoff allows a visitor (or embed SDK) to directly request human agent handoff without waiting for LLM.
func (h *ChatHandler) RequestHumanHandoff(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "访客主动点击转人工客服"
	}

	pkg, err := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
		WorkspaceID:       p.WorkspaceID,
		ConversationID:    convID,
		Reason:            "visitor_button_handoff",
		Intent:            reason,
		VerifiedEntities:  map[string]any{"buyer_external_id": p.ExternalID},
		ActionsTaken:      []string{"visitor_direct_handoff"},
		SuggestedNextStep: "客户主动发起人工服务请求，历史对话与订单/图片凭证已同步，请坐席尽快接管。",
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "human_handling",
		"handoff_package": pkg,
	})
}

type messageAttachmentInput struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	URL          string `json:"url"`
	AnalysisText string `json:"analysis_text"`
}

func (h *ChatHandler) SendVisitorMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Content     string                   `json:"content"`
		Card        map[string]any           `json:"card,omitempty"`
		Attachments []messageAttachmentInput `json:"attachments,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" && req.Card != nil {
		if oid, ok := req.Card["order_id"].(string); ok && oid != "" {
			req.Content = "我发送了订单卡片：" + oid + "，请帮我查看并协助处理。"
		}
	}
	if req.Content == "" && len(req.Attachments) > 0 {
		req.Content = fmt.Sprintf("我上传了 %d 张图片凭证，请帮我核实并协助处理。", len(req.Attachments))
	}
	if req.Content == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "message content is required"))
		return
	}

	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if uuid.UUID(conv.VisitorID.Bytes) != p.SubjectID {
		apperror.WriteHTTP(w, apperror.Forbidden("forbidden", "conversation belongs to another visitor"))
		return
	}

	visitorMeta := map[string]any{}
	if req.Card != nil {
		visitorMeta["card"] = req.Card
	}
	if len(req.Attachments) > 0 {
		visitorMeta["attachments"] = req.Attachments
	}
	var metaArg map[string]any
	if len(visitorMeta) > 0 {
		metaArg = visitorMeta
	}

	msg, err := h.convSvc.AppendMessage(r.Context(), p.WorkspaceID, convID, "visitor", p.SubjectID.String(), req.Content, metaArg)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	// Automatically extract durable cross-session facts/preferences into visitor long-term memory.
	if h.memorySvc != nil {
		go h.memorySvc.ExtractAndSave(context.Background(), p.WorkspaceID, p.SubjectID, req.Content)
	}

	if h.broker != nil {
		_ = h.broker.PublishWorkspace(r.Context(), p.WorkspaceID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"message_id":  uuid.UUID(msg.ID.Bytes).String(),
				"role":        "visitor",
				"content":     req.Content,
				"attachments": req.Attachments,
				"created_at":  msg.CreatedAt.Time,
			},
		})
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	emit := func(evt assistant.AGUIEvent) {
		if frame, mErr := evt.MarshalSSE(); mErr == nil {
			_, _ = w.Write(frame)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}

	if conv.Status == string(conversation.StatusHumanHandling) {
		emit(assistant.AGUIEvent{
			Type:      "CUSTOM",
			ThreadID:  convID.String(),
			Name:      "ROUTED_TO_OPERATOR",
			Value:     map[string]any{"status": conv.Status},
			Timestamp: time.Now().UnixMilli(),
		})
		emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
		return
	}

	if h.handoffSvc != nil && handoff.IsExplicitHumanRequest(req.Content) {
		pkg, hErr := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
			WorkspaceID:       p.WorkspaceID,
			ConversationID:    convID,
			Reason:            "visitor_requested_human",
			Intent:            req.Content,
			VerifiedEntities:  map[string]any{"buyer_external_id": p.ExternalID},
			ActionsTaken:      []string{"explicit_human_request_guardrail"},
			SuggestedNextStep: "访客主动要求人工服务，请坐席立即接待。",
		})
		if hErr != nil {
			emit(assistant.AGUIEvent{Type: "RUN_ERROR", ThreadID: convID.String(), Message: hErr.Error(), Timestamp: time.Now().UnixMilli()})
			return
		}
		emit(assistant.AGUIEvent{
			Type:     "CUSTOM",
			ThreadID: convID.String(),
			Name:     "HANDOFF_CREATED",
			Value: map[string]any{
				"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
				"reason":              pkg.Reason,
				"intent":              pkg.Intent,
				"suggested_next_step": pkg.SuggestedNextStep,
			},
			Timestamp: time.Now().UnixMilli(),
		})
		emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
		return
	}

	lockToken := uuid.NewString()
	if h.broker != nil {
		acquired, lErr := h.broker.AcquireConvLock(r.Context(), convID, lockToken, 60*time.Second)
		if lErr == nil && !acquired {
			_ = h.broker.EnqueueBurst(r.Context(), convID, req.Content)
			emit(assistant.AGUIEvent{
				Type:      "CUSTOM",
				ThreadID:  convID.String(),
				Name:      "MESSAGE_QUEUED",
				Value:     map[string]any{"queued": true},
				Timestamp: time.Now().UnixMilli(),
			})
			emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
			return
		}
		defer func() {
			relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = h.broker.ReleaseConvLock(relCtx, convID, lockToken)
		}()
	}

	// Enrich prompt with vision analysis from any uploaded image attachments.
	currentPrompt := req.Content
	if len(req.Attachments) > 0 {
		var sb strings.Builder
		sb.WriteString(req.Content)
		sb.WriteString("\n\n【客户随消息上传的图片凭证解析】")
		for i, att := range req.Attachments {
			fmt.Fprintf(&sb, "\n%d. 文件：%s — %s", i+1, att.Filename, att.AnalysisText)
		}
		currentPrompt = sb.String()
	}

	var customInstructions string
	if h.settingsSvc != nil {
		if wsCfg, err := h.settingsSvc.Get(r.Context(), p.WorkspaceID); err == nil && strings.TrimSpace(wsCfg.SystemPrompt) != "" {
			customInstructions = wsCfg.SystemPrompt
		}
	}

	for {
		for evt, streamErr := range h.engine.RunStream(r.Context(), assistant.RunInput{
			WorkspaceID:     p.WorkspaceID,
			ConversationID:  convID,
			VisitorID:       p.SubjectID,
			BuyerExternalID: p.ExternalID,
			UserMessage:     currentPrompt,
			Instructions:    customInstructions,
		}) {
			emit(evt)
			if streamErr != nil {
				return
			}
		}

		if h.broker == nil {
			return
		}
		queued, qErr := h.broker.DrainBurst(r.Context(), convID)
		if qErr != nil || len(queued) == 0 {
			return
		}
		currentPrompt = strings.Join(queued, "\n")
	}
}

func (h *ChatHandler) ListDeskConversations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	limit := int32(50)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = int32(v)
		}
	}
	rows, err := h.convSvc.ListByWorkspace(r.Context(), p.WorkspaceID, status, limit)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": rows})
}

func (h *ChatHandler) GetDeskConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	msgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var latestHandoff any
	if h.handoffSvc != nil {
		if pkg, err := h.handoffSvc.GetLatestForConversation(r.Context(), p.WorkspaceID, convID); err == nil && pkg != nil {
			latestHandoff = pkg
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation":    conv,
		"messages":        msgs,
		"handoff_package": latestHandoff,
	})
}

var _ pgtype.UUID
