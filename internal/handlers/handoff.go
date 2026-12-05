package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// HandoffHandler serves Operator takeover, public/internal replies, return-to-AI, resolve, CSAT, and live SSE streams.
type HandoffHandler struct {
	svc     *handoff.Service
	convSvc *conversation.Service
	broker  *realtime.Broker
}

func NewHandoffHandler(svc *handoff.Service, convSvc *conversation.Service, broker *realtime.Broker) *HandoffHandler {
	return &HandoffHandler{svc: svc, convSvc: convSvc, broker: broker}
}

func (h *HandoffHandler) ListDeskHandoffs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	status := r.URL.Query().Get("status")
	rows, err := h.svc.ListByWorkspace(r.Context(), p.WorkspaceID, status, 50)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoffs": rows})
}

func (h *HandoffHandler) ClaimConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.svc.Claim(r.Context(), p, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (h *HandoffHandler) OperatorReply(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Content     string                    `json:"content"`
		Visibility  string                    `json:"visibility"` // "public" | "internal"
		Attachments []handoff.ReplyAttachment `json:"attachments,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	msg, err := h.svc.SendOperatorReplyWithAttachments(r.Context(), p, convID, req.Content, req.Visibility, req.Attachments)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (h *HandoffHandler) ReturnToAI(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	conv, err := h.svc.ReturnToAI(r.Context(), p, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (h *HandoffHandler) ResolveConversation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	conv, err := h.svc.Resolve(r.Context(), p, convID, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (h *HandoffHandler) SubmitCSAT(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	var req struct {
		Score   int    `json:"score"`
		Comment string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if err := h.svc.RecordCSAT(r.Context(), p, convID, req.Score, req.Comment); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (h *HandoffHandler) GetCSAT(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	status, err := h.svc.GetCSATStatus(r.Context(), p, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *HandoffHandler) StreamVisitorEvents(w http.ResponseWriter, r *http.Request) {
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

	sub := h.broker.SubscribeConversation(r.Context(), convID)
	defer sub.Close()
	streamPubSub(w, r, sub, h.broker.Done())
}

func (h *HandoffHandler) StreamDeskEvents(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	sub := h.broker.SubscribeWorkspace(r.Context(), p.WorkspaceID)
	defer sub.Close()
	streamPubSub(w, r, sub, h.broker.Done())
}

func streamPubSub(w http.ResponseWriter, r *http.Request, sub *redis.PubSub, shutdownDone <-chan struct{}) {
	select {
	case <-shutdownDone:
		return
	default:
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)

	// Send initial connected frame so clients know the stream is live.
	_, _ = fmt.Fprint(w, "data: {\"type\":\"CONNECTED\"}\n\n")
	if flusher != nil {
		flusher.Flush()
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	ch := sub.Channel()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-shutdownDone:
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		case msg, ok := <-ch:
			if !ok {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg.Payload)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
