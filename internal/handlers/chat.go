package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/assistant"
	"github.com/9Ashwin/relaydesk/internal/auth"
	"github.com/9Ashwin/relaydesk/internal/conversation"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// ChatHandler serves Visitor and Operator conversation endpoints plus AG-UI SSE streaming.
type ChatHandler struct {
	convSvc *conversation.Service
	engine  *assistant.Engine
}

func NewChatHandler(convSvc *conversation.Service, engine *assistant.Engine) *ChatHandler {
	return &ChatHandler{convSvc: convSvc, engine: engine}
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
	msgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conv, "messages": msgs})
}

func (h *ChatHandler) SendVisitorMessage(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	req.Content = strings.TrimSpace(req.Content)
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

	if _, err := h.convSvc.AppendMessage(r.Context(), p.WorkspaceID, convID, "visitor", p.SubjectID.String(), req.Content, nil); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	// Stream AG-UI SSE events.
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	for evt, streamErr := range h.engine.RunStream(r.Context(), assistant.RunInput{
		WorkspaceID:     p.WorkspaceID,
		ConversationID:  convID,
		VisitorID:       p.SubjectID,
		BuyerExternalID: p.ExternalID,
		UserMessage:     req.Content,
	}) {
		frame, mErr := evt.MarshalSSE()
		if mErr == nil {
			_, _ = w.Write(frame)
			if flusher != nil {
				flusher.Flush()
			}
		}
		if streamErr != nil {
			return
		}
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
	writeJSON(w, http.StatusOK, map[string]any{"conversation": conv, "messages": msgs})
}
