package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/assistant"
	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/conversation"
	"github.com/9Ashwin/relaydesk/internal/handoff"
	"github.com/9Ashwin/relaydesk/internal/realtime"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// ChatHandler serves Visitor and Operator conversation endpoints plus AG-UI SSE streaming.
type ChatHandler struct {
	convSvc    *conversation.Service
	engine     *assistant.Engine
	handoffSvc *handoff.Service
	broker     *realtime.Broker
}

func NewChatHandler(convSvc *conversation.Service, engine *assistant.Engine, handoffSvc *handoff.Service, broker *realtime.Broker) *ChatHandler {
	return &ChatHandler{
		convSvc:    convSvc,
		engine:     engine,
		handoffSvc: handoffSvc,
		broker:     broker,
	}
}

func (h *ChatHandler) CreateVisitorConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	conv, err := h.convSvc.Create(r.Context(), p.WorkspaceID, p.SubjectID, p.ExternalID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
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
	// Strictly filter out private internal Operator notes from Visitor responses.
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

func (h *ChatHandler) SendVisitorMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Content string         `json:"content"`
		Card    map[string]any `json:"card,omitempty"`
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

	var visitorMeta map[string]any
	if req.Card != nil {
		visitorMeta = map[string]any{"card": req.Card}
	}
	msg, err := h.convSvc.AppendMessage(r.Context(), p.WorkspaceID, convID, "visitor", p.SubjectID.String(), req.Content, visitorMeta)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	if h.broker != nil {
		_ = h.broker.PublishWorkspace(r.Context(), p.WorkspaceID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"message_id": uuid.UUID(msg.ID.Bytes).String(),
				"role":       "visitor",
				"content":    req.Content,
				"created_at": msg.CreatedAt.Time,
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

	// 1. If already owned by a human Operator, route directly without invoking Assistant.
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

	// 2. Deterministic input guardrail: honor explicit human requests immediately on first ask.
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

	// 3. Per-conversation Redis lock + burst message coalescing.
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

	currentPrompt := req.Content
	for {
		for evt, streamErr := range h.engine.RunStream(r.Context(), assistant.RunInput{
			WorkspaceID:     p.WorkspaceID,
			ConversationID:  convID,
			VisitorID:       p.SubjectID,
			BuyerExternalID: p.ExternalID,
			UserMessage:     currentPrompt,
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
