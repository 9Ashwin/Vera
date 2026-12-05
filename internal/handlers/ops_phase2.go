package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// OpsPhase2Handler serves Phase 2 operations endpoints:
// Visitor Order Picker / Proactive Prompts / Message Feedback,
// Operator CRM / Copilot Assist / Tickets / Feedback Review / Fallback Rules.
type OpsPhase2Handler struct {
	queries     *sqlc.Queries
	convSvc     *conversation.Service
	ecomSvc     ecommerce.Provider
	kbSvc       *knowledge.Service
	engine      *assistant.Engine
	ticketSvc   *ticket.Service
	fallbackSvc *fallback.Service
	authSvc     *auth.Service
	settingsSvc *settings.Service
	tp          *telemetry.Provider
}

func (h *OpsPhase2Handler) SetSettingsService(s *settings.Service) {
	h.settingsSvc = s
}

func NewOpsPhase2Handler(
	queries *sqlc.Queries,
	convSvc *conversation.Service,
	ecomSvc ecommerce.Provider,
	kbSvc *knowledge.Service,
	engine *assistant.Engine,
	ticketSvc *ticket.Service,
	fallbackSvc *fallback.Service,
	authSvc *auth.Service,
	tp *telemetry.Provider,
) *OpsPhase2Handler {
	return &OpsPhase2Handler{
		queries:     queries,
		convSvc:     convSvc,
		ecomSvc:     ecomSvc,
		kbSvc:       kbSvc,
		engine:      engine,
		ticketSvc:   ticketSvc,
		fallbackSvc: fallbackSvc,
		authSvc:     authSvc,
		tp:          tp,
	}
}

// --- Visitor Self-Service Orders, Proactive Prompts & Message Feedback ---

func (h *OpsPhase2Handler) ListVisitorOrders(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	tab := r.URL.Query().Get("tab")
	orders := h.ecomSvc.ListOrdersByBuyer(p.ExternalID, tab)
	writeJSON(w, http.StatusOK, map[string]any{
		"orders":        orders,
		"tab":           tab,
		"tabs":          visitorOrderTabs(),
		"service_hours": buildServiceHoursHint(r.Context(), h.settingsSvc, p.WorkspaceID),
	})
}

func (h *OpsPhase2Handler) GetProactivePrompts(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	res := h.ecomSvc.BuildProactivePrompts(p.ExternalID)
	writeJSON(w, http.StatusOK, res)
}

func (h *OpsPhase2Handler) SubmitMessageFeedback(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return
	}
	msgID, err := uuid.Parse(chi.URLParam(r, "messageId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_message_id", "invalid message id"))
		return
	}
	var req struct {
		Rating string `json:"rating"` // up | down
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if req.Rating != "up" && req.Rating != "down" {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_rating", "rating must be 'up' or 'down'"))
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

	msg, err := h.queries.GetMessageByID(r.Context(), sqlc.GetMessageByIDParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: msgID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			apperror.WriteHTTP(w, apperror.NotFound("message_not_found", "message not found"))
			return
		}
		apperror.WriteHTTP(w, apperror.Internal("load message", err))
		return
	}
	if uuid.UUID(msg.ConversationID.Bytes) != convID {
		apperror.WriteHTTP(w, apperror.BadRequest("message_mismatch", "message does not belong to conversation"))
		return
	}

	fb, err := h.queries.UpsertMessageFeedback(r.Context(), sqlc.UpsertMessageFeedbackParams{
		WorkspaceID:    pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		MessageID:      pgtype.UUID{Bytes: msgID, Valid: true},
		VisitorID:      pgtype.UUID{Bytes: p.SubjectID, Valid: true},
		Rating:         req.Rating,
		Reason:         strings.TrimSpace(req.Reason),
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("save message feedback", err))
		return
	}
	// Forward visitor feedback as a Langfuse Score when trace_id is present on the message.
	if h.tp != nil {
		var meta map[string]any
		if json.Unmarshal(msg.Metadata, &meta) == nil {
			if traceID, ok := meta["trace_id"].(string); ok && traceID != "" {
				scoreVal := 1.0
				if req.Rating == "down" {
					scoreVal = 0.0
				}
				go h.tp.PostScore(context.Background(), telemetry.ScoreInput{
					TraceID: traceID,
					Name:    "visitor_feedback",
					Value:   scoreVal,
					Comment: strings.TrimSpace(req.Reason),
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, fb)
}

// --- Operator CRM Context & Copilot Assist ---

func (h *OpsPhase2Handler) GetConversationCRM(w http.ResponseWriter, r *http.Request) {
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
	visitorID := uuid.UUID(conv.VisitorID.Bytes)
	vis, err := h.queries.GetVisitorByID(r.Context(), sqlc.GetVisitorByIDParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("load visitor profile", err))
		return
	}

	rawOrders := h.ecomSvc.ListOrdersByBuyer(vis.ExternalID, "all")
	orders := maskOrderPII(rawOrders)
	tickets, _ := h.ticketSvc.ListByVisitor(r.Context(), p.WorkspaceID, visitorID, 15)
	convs, _ := h.convSvc.ListByVisitor(r.Context(), p.WorkspaceID, visitorID, 10)

	tier := "普通会员"
	tags := []string{"线上访客"}
	for _, ord := range rawOrders {
		if ord.AmountCNY >= 1000 {
			tier = "VIP 会员"
			tags = append(tags, "高价值订单")
			break
		}
	}
	for _, ord := range rawOrders {
		if ord.Status == "in_transit" {
			tags = append(tags, "在途包裹")
			break
		}
	}

	canReveal := p.Role == auth.RoleOperator || p.Role == auth.RoleAdmin || p.Role == auth.RoleOwner
	phoneMasked := h.lookupMaskedBuyerPhone(r.Context(), vis.ExternalID)

	writeJSON(w, http.StatusOK, map[string]any{
		"visitor": map[string]any{
			"id":                 visitorID.String(),
			"external_id":        vis.ExternalID,
			"display_name":       vis.DisplayName,
			"phone_masked":       phoneMasked,
			"tier":               tier,
			"tags":               tags,
			"conversation_count": len(convs),
			"created_at":         vis.CreatedAt.Time,
		},
		"pii_masking": map[string]any{
			"masked":     true,
			"can_reveal": canReveal,
		},
		"orders":  orders,
		"tickets": tickets,
	})
}

func (h *OpsPhase2Handler) GenerateCopilotAssist(w http.ResponseWriter, r *http.Request) {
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
	visitorID := uuid.UUID(conv.VisitorID.Bytes)
	vis, _ := h.queries.GetVisitorByID(r.Context(), sqlc.GetVisitorByIDParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	msgs, err := h.convSvc.ListMessages(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	// Build concise transcript and locate latest visitor message for BM25 policy lookup.
	transcript := make([]string, 0, len(msgs))
	lastVisitorQuery := ""
	startIdx := 0
	if len(msgs) > 12 {
		startIdx = len(msgs) - 12
	}
	for _, m := range msgs[startIdx:] {
		var meta map[string]any
		_ = json.Unmarshal(m.Metadata, &meta)
		if meta["visibility"] == "internal" {
			continue
		}
		transcript = append(transcript, fmt.Sprintf("[%s] %s", m.Role, m.Content))
		if m.Role == "visitor" && strings.TrimSpace(m.Content) != "" {
			lastVisitorQuery = m.Content
		}
	}

	orders := h.ecomSvc.ListOrdersByBuyer(vis.ExternalID, "all")
	orderSummaries := make([]string, 0, len(orders))
	for _, ord := range orders {
		orderSummaries = append(orderSummaries, fmt.Sprintf("%s | %s | ¥%.2f | 状态:%s | 物流:%s %s（%s）",
			ord.OrderID, ord.ItemName, ord.AmountCNY, ord.Status, ord.Carrier, ord.TrackingNo, ord.ShippingNote))
	}

	citations := make([]assistant.AssistCitation, 0, 3)
	if lastVisitorQuery != "" && h.kbSvc != nil {
		if hits, kErr := h.kbSvc.Search(r.Context(), p.WorkspaceID, lastVisitorQuery, 3); kErr == nil {
			for _, hit := range hits {
				excerpt := hit.Content
				if len([]rune(excerpt)) > 260 {
					excerpt = string([]rune(excerpt)[:260]) + "…"
				}
				citations = append(citations, assistant.AssistCitation{
					DocID:   hit.DocID.String(),
					Title:   hit.Title,
					Score:   hit.Score,
					Excerpt: excerpt,
				})
			}
		}
	}

	suggestion := h.engine.GenerateAssist(r.Context(), assistant.AssistInput{
		BuyerExternalID: vis.ExternalID,
		Transcript:      transcript,
		OrderSummaries:  orderSummaries,
		Citations:       citations,
	})

	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "copilot.assist", "conversation", convID.String(), map[string]any{
			"confidence": suggestion.Confidence,
			"model_name": suggestion.ModelName,
		})
	}
	writeJSON(w, http.StatusOK, suggestion)
}

// --- Tickets ---

func (h *OpsPhase2Handler) CreateTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		ConversationID string         `json:"conversation_id"`
		VisitorID      string         `json:"visitor_id"`
		UniqueKey      string         `json:"unique_key"`
		Title          string         `json:"title"`
		Description    string         `json:"description"`
		Category       string         `json:"category"`
		Priority       string         `json:"priority"`
		AssigneeID     string         `json:"assignee_id"`
		CustomFields   map[string]any `json:"custom_fields"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}

	in := ticket.CreateInput{
		WorkspaceID:         p.WorkspaceID,
		UniqueKey:           req.UniqueKey,
		Title:               req.Title,
		Description:         req.Description,
		Category:            req.Category,
		Priority:            req.Priority,
		CreatedByOperatorID: &p.SubjectID,
		CustomFields:        req.CustomFields,
	}
	if req.ConversationID != "" {
		cid, err := uuid.Parse(req.ConversationID)
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_conversation_id", "invalid conversation_id"))
			return
		}
		in.ConversationID = &cid
		// Auto-resolve visitor_id from conversation if omitted.
		if req.VisitorID == "" {
			if conv, cErr := h.convSvc.Get(r.Context(), p.WorkspaceID, cid); cErr == nil {
				vid := uuid.UUID(conv.VisitorID.Bytes)
				in.VisitorID = &vid
			}
		}
	}
	if req.VisitorID != "" {
		vid, err := uuid.Parse(req.VisitorID)
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_visitor_id", "invalid visitor_id"))
			return
		}
		in.VisitorID = &vid
	}
	if req.AssigneeID != "" {
		aid, err := uuid.Parse(req.AssigneeID)
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_assignee_id", "invalid assignee_id"))
			return
		}
		in.AssigneeID = &aid
	}

	created, err := h.ticketSvc.Create(r.Context(), in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.authSvc != nil {
		_ = h.authSvc.RecordAudit(r.Context(), p.WorkspaceID, "operator", p.SubjectID.String(), "ticket.create", "ticket", uuid.UUID(created.ID.Bytes).String(), map[string]any{
			"priority": created.Priority,
			"category": created.Category,
		})
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *OpsPhase2Handler) ListTickets(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	filter := ticket.ListFilter{
		Status:   r.URL.Query().Get("status"),
		Priority: r.URL.Query().Get("priority"),
	}
	if r.URL.Query().Get("mine") == "true" {
		id := p.SubjectID
		filter.AssigneeID = &id
	} else if aid := r.URL.Query().Get("assignee_id"); aid != "" {
		if parsed, err := uuid.Parse(aid); err == nil {
			filter.AssigneeID = &parsed
		}
	}
	if cid := r.URL.Query().Get("conversation_id"); cid != "" {
		if parsed, err := uuid.Parse(cid); err == nil {
			filter.ConversationID = &parsed
		}
	}
	rows, err := h.ticketSvc.List(r.Context(), p.WorkspaceID, filter)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	stats, _ := h.ticketSvc.Stats(r.Context(), p.WorkspaceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"tickets": rows,
		"stats":   stats,
	})
}

func (h *OpsPhase2Handler) GetTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	detail, err := h.ticketSvc.GetWithEvents(r.Context(), p.WorkspaceID, ticketID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *OpsPhase2Handler) ClaimTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	updated, err := h.ticketSvc.Claim(r.Context(), p.WorkspaceID, ticketID, p.SubjectID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *OpsPhase2Handler) TransferTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	var req struct {
		TargetOperatorID string `json:"target_operator_id"`
		Note             string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	targetID, err := uuid.Parse(req.TargetOperatorID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_operator_id", "invalid target_operator_id"))
		return
	}
	updated, err := h.ticketSvc.Transfer(r.Context(), p.WorkspaceID, ticketID, p.SubjectID, targetID, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *OpsPhase2Handler) ReplyTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	ev, err := h.ticketSvc.Reply(r.Context(), p.WorkspaceID, ticketID, p.SubjectID, req.Body)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (h *OpsPhase2Handler) UpdateTicketStatus(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	var req struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	updated, err := h.ticketSvc.UpdateStatus(r.Context(), p.WorkspaceID, ticketID, p.SubjectID, req.Status, req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *OpsPhase2Handler) UrgeTicket(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ticketID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid ticket id"))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	updated, err := h.ticketSvc.Urge(r.Context(), p.WorkspaceID, ticketID, "operator", p.SubjectID.String(), req.Note)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// --- Feedback Review Queue & Fallback Rules ---

func (h *OpsPhase2Handler) ListFeedback(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rating := r.URL.Query().Get("rating")
	status := r.URL.Query().Get("status")
	rows, err := h.queries.ListMessageFeedback(r.Context(), sqlc.ListMessageFeedbackParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		Column2:     rating,
		Column3:     status,
		Limit:       50,
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list message feedback", err))
		return
	}
	stats, _ := h.queries.CountFeedbackStats(r.Context(), pgtype.UUID{Bytes: p.WorkspaceID, Valid: true})
	writeJSON(w, http.StatusOK, map[string]any{
		"feedback": rows,
		"stats":    stats,
	})
}

func (h *OpsPhase2Handler) UpdateFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	fbID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid feedback id"))
		return
	}
	var req struct {
		Status string `json:"status"` // open | reviewed | resolved
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if req.Status != "open" && req.Status != "reviewed" && req.Status != "resolved" {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_status", "status must be open, reviewed, or resolved"))
		return
	}
	updated, err := h.queries.UpdateMessageFeedbackStatus(r.Context(), sqlc.UpdateMessageFeedbackStatusParams{
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		ID:          pgtype.UUID{Bytes: fbID, Valid: true},
		Status:      req.Status,
		ReviewedBy:  pgtype.UUID{Bytes: p.SubjectID, Valid: true},
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("update feedback status", err))
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *OpsPhase2Handler) ListFallbackRules(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rules, err := h.fallbackSvc.ListRules(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list fallback rules", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (h *OpsPhase2Handler) UpsertFallbackRule(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req fallback.RuleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	rule, err := h.fallbackSvc.UpsertRule(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *OpsPhase2Handler) ToggleFallbackRule(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ruleID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid rule id"))
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	rule, err := h.fallbackSvc.ToggleRule(r.Context(), p.WorkspaceID, ruleID, req.Enabled)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("toggle fallback rule", err))
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *OpsPhase2Handler) ListOperators(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	ops, err := h.queries.ListWorkspaceOperators(r.Context(), pgtype.UUID{Bytes: p.WorkspaceID, Valid: true})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list operators", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"operators": ops})
}
