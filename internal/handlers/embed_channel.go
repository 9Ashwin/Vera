package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/embedchannel"
	"github.com/9Ashwin/vera/internal/embedpolicy"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type embedChannelCtxKeyType struct{}

var embedChannelCtxKey = embedChannelCtxKeyType{}

type embedAuthInfo struct {
	Channel sqlc.EmbedChannel
	Token   string
}

func embedInfoFromContext(ctx context.Context) (embedAuthInfo, bool) {
	v, ok := ctx.Value(embedChannelCtxKey).(embedAuthInfo)
	return v, ok
}

// EmbedChannelHandler exposes Desk Embed Channel management APIs, CSP frame-policy resolution,
// and authenticated public embed session/chat endpoints.
type EmbedChannelHandler struct {
	svc         *embedchannel.Service
	queries     *sqlc.Queries
	convSvc     *conversation.Service
	engine      *assistant.Engine
	handoffSvc  *handoff.Service
	opsProSvc   *opspro.Service
	settingsSvc *settings.Service
	memorySvc   *memory.Service
	broker      *realtime.Broker
	runRegistry *realtime.RunRegistry
}

// NewEmbedChannelHandler builds an EmbedChannelHandler.
func NewEmbedChannelHandler(
	svc *embedchannel.Service,
	queries *sqlc.Queries,
	convSvc *conversation.Service,
	engine *assistant.Engine,
	handoffSvc *handoff.Service,
	opsProSvc *opspro.Service,
	settingsSvc *settings.Service,
	memorySvc *memory.Service,
	broker *realtime.Broker,
	runRegistry *realtime.RunRegistry,
) *EmbedChannelHandler {
	return &EmbedChannelHandler{
		svc:         svc,
		queries:     queries,
		convSvc:     convSvc,
		engine:      engine,
		handoffSvc:  handoffSvc,
		opsProSvc:   opsProSvc,
		settingsSvc: settingsSvc,
		memorySvc:   memorySvc,
		broker:      broker,
		runRegistry: runRegistry,
	}
}

// --- Desk Admin APIs (/api/v1/desk/embed-channels/*) ---

func (h *EmbedChannelHandler) List(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	channels, err := h.svc.List(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels})
}

func (h *EmbedChannelHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid embed channel id"))
		return
	}
	dto, err := h.svc.GetByWorkspace(r.Context(), p.WorkspaceID, chID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (h *EmbedChannelHandler) Create(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in embedchannel.UpsertInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	created, err := h.svc.Create(r.Context(), p.WorkspaceID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *EmbedChannelHandler) Update(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid embed channel id"))
		return
	}
	var in embedchannel.UpsertInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	updated, err := h.svc.Update(r.Context(), p.WorkspaceID, chID, in)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *EmbedChannelHandler) Delete(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid embed channel id"))
		return
	}
	if err := h.svc.Delete(r.Context(), p.WorkspaceID, chID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *EmbedChannelHandler) RotateToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid embed channel id"))
		return
	}
	dto, err := h.svc.RotateToken(r.Context(), p.WorkspaceID, chID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

// PreviewToken mints a short-lived ems_ token for live previewing in Desk without leaking the publish token.
func (h *EmbedChannelHandler) PreviewToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	chID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid embed channel id"))
		return
	}
	if _, err := h.svc.GetByWorkspace(r.Context(), p.WorkspaceID, chID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	tok, ttlSec, err := h.svc.Sessions().IssueSessionToken(r.Context(), chID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("issue preview token", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_token": tok,
		"expires_in":    ttlSec,
	})
}

// --- Frame Policy Endpoint (GET /api/v1/embed-frame-policy) ---

// FramePolicy returns Content-Security-Policy frame-ancestors for Nginx auth_request or direct reverse proxies.
// No token or configuration secrets are returned; disabled or missing channels fail closed.
func (h *EmbedChannelHandler) FramePolicy(w http.ResponseWriter, r *http.Request) {
	rawID := strings.TrimSpace(r.URL.Query().Get("channel_id"))
	if rawID == "" {
		rawID = extractChannelIDFromPageURI(r.Header.Get("X-Embed-Page-URI"))
	}
	w.Header().Set("Cache-Control", "no-store")
	chID, err := uuid.Parse(rawID)
	if err != nil {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.WriteHeader(http.StatusForbidden)
		return
	}
	csp, status := h.svc.FramePolicy(r.Context(), chID)
	w.Header().Set("Content-Security-Policy", csp)
	w.WriteHeader(status)
}

func extractChannelIDFromPageURI(rawURI string) string {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if _, after, ok := strings.Cut(trimmed, "/embed/"); ok {
		seg, _, _ := strings.Cut(after, "/")
		return strings.TrimSpace(seg)
	}
	return ""
}

// --- Public Embed Auth Middleware & Endpoints (/api/v1/embed/{channelId}/*) ---

// EmbedAuth validates Authorization: Embed <token>, host origin allowlists, and 3-tier rate limits.
// Tokens are accepted strictly via the Authorization header (never via URL query string).
func (h *EmbedChannelHandler) EmbedAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "channelId")))
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_channel_id", "invalid embed channel id"))
			return
		}

		rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
		tok, ok := strings.CutPrefix(rawAuth, "Embed ")
		if !ok || strings.TrimSpace(tok) == "" {
			apperror.WriteHTTP(w, apperror.Unauthorized("missing_embed_token", "Authorization: Embed <token> header is required"))
			return
		}
		tok = strings.TrimSpace(tok)

		var ch sqlc.EmbedChannel
		if embedchannel.IsSessionToken(tok) {
			boundChID, found, rErr := h.svc.Sessions().ResolveSessionToken(r.Context(), tok)
			if rErr != nil || !found || boundChID != chID {
				apperror.WriteHTTP(w, apperror.Unauthorized("invalid_embed_token", "invalid embed channel or session token"))
				return
			}
			ch, err = h.svc.LookupEnabled(r.Context(), chID)
		} else {
			ch, err = h.svc.LookupForEmbed(r.Context(), chID, tok)
		}
		if err != nil {
			if errors.Is(err, embedchannel.ErrChannelDisabled) {
				apperror.WriteHTTP(w, apperror.Forbidden("embed_channel_disabled", "embed channel is disabled"))
				return
			}
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_embed_token", "invalid embed channel or token"))
			return
		}

		patterns := embedchannel.DecodeOrigins(ch.AllowedOrigins)
		origin := requestEmbedOrigin(r)
		requiresOriginCheck := strings.HasSuffix(r.URL.Path, "/exchange") || !isSameOriginEmbedRequest(r, origin)
		if requiresOriginCheck && !embedpolicy.Allows(origin, patterns) {
			apperror.WriteHTTP(w, apperror.Forbidden("origin_not_allowed", "origin is not allowed for this embed channel"))
			return
		}

		allowed, rlMsg := h.svc.Limiter().Allow(
			r.Context(),
			chID,
			extractRequestIP(r),
			int(ch.RateLimitPerMinute),
			int(ch.RateLimitPerDay),
		)
		if !allowed {
			apperror.WriteHTTP(w, apperror.TooManyRequests("embed_rate_limit_exceeded", rlMsg))
			return
		}

		ctx := context.WithValue(r.Context(), embedChannelCtxKey, embedAuthInfo{Channel: ch, Token: tok})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ExchangeSessionToken exchanges a server-held publish token (vera_em_) for a 30-minute vera_ems_ token.
func (h *EmbedChannelHandler) ExchangeSessionToken(w http.ResponseWriter, r *http.Request) {
	info, ok := embedInfoFromContext(r.Context())
	if !ok {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "embed authentication required"))
		return
	}
	if embedchannel.IsSessionToken(info.Token) {
		apperror.WriteHTTP(w, apperror.Unauthorized("publish_token_required", "exchange requires publish token, not session token"))
		return
	}
	chID := uuid.UUID(info.Channel.ID.Bytes)
	tok, ttlSec, err := h.svc.Sessions().IssueSessionToken(r.Context(), chID)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("issue session token", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_token": tok,
		"expires_in":    ttlSec,
	})
}

// GetConfig returns safe, secret-free UI rendering settings for the embed channel.
func (h *EmbedChannelHandler) GetConfig(w http.ResponseWriter, r *http.Request) {
	info, ok := embedInfoFromContext(r.Context())
	if !ok {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "embed authentication required"))
		return
	}
	writeJSON(w, http.StatusOK, h.svc.BuildPublicConfig(r.Context(), info.Channel))
}

// CreateSession creates a channel-bound visitor conversation and returns its HMAC session proof (sig).
func (h *EmbedChannelHandler) CreateSession(w http.ResponseWriter, r *http.Request) {
	info, ok := embedInfoFromContext(r.Context())
	if !ok {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "embed authentication required"))
		return
	}
	var req struct {
		VisitorID   string         `json:"visitor_id"`
		DisplayName string         `json:"display_name"`
		Context     map[string]any `json:"context,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	ch := info.Channel
	chID := uuid.UUID(ch.ID.Bytes)
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	extVisitorID := cmp.Or(
		strings.TrimSpace(r.Header.Get("X-Embed-Visitor")),
		strings.TrimSpace(req.VisitorID),
	)
	if extVisitorID == "" {
		extVisitorID = "embed-" + chID.String()[:8] + "-" + uuid.NewString()[:8]
	}
	displayName := cmp.Or(strings.TrimSpace(req.DisplayName), ch.Name+"访客")
	metaBytes, _ := json.Marshal(map[string]any{
		"channel":          "embed",
		"embed_channel_id": chID.String(),
	})

	visitor, err := h.queries.UpsertVisitor(r.Context(), sqlc.UpsertVisitorParams{
		WorkspaceID: ch.WorkspaceID,
		ExternalID:  extVisitorID,
		DisplayName: displayName,
		Metadata:    metaBytes,
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("upsert embed visitor", err))
		return
	}

	conv, err := h.convSvc.Create(r.Context(), wsID, uuid.UUID(visitor.ID.Bytes), extVisitorID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	convID := uuid.UUID(conv.ID.Bytes)
	skillGroup := cmp.Or(ch.DefaultSkillGroupSlug, "general")
	if err := h.queries.SetConversationEmbedChannel(r.Context(), sqlc.SetConversationEmbedChannelParams{
		ID:             conv.ID,
		EmbedChannelID: ch.ID,
		SkillGroupSlug: skillGroup,
	}); err != nil {
		apperror.WriteHTTP(w, apperror.Internal("bind conversation embed channel", err))
		return
	}

	sig := embedchannel.SignSession(ch.PublishToken, chID, convID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"conversation_id":  convID.String(),
		"sig":              sig,
		"visitor_id":       extVisitorID,
		"skill_group_slug": skillGroup,
	})
}

func (h *EmbedChannelHandler) verifyAndLoadEmbedConv(w http.ResponseWriter, r *http.Request) (embedAuthInfo, sqlc.Conversation, bool) {
	info, ok := embedInfoFromContext(r.Context())
	if !ok {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "embed authentication required"))
		return embedAuthInfo{}, sqlc.Conversation{}, false
	}
	convID, err := uuid.Parse(chi.URLParam(r, "convId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid conversation id"))
		return embedAuthInfo{}, sqlc.Conversation{}, false
	}
	ch := info.Channel
	chID := uuid.UUID(ch.ID.Bytes)
	sig := strings.TrimSpace(r.Header.Get("X-Embed-Session"))
	if !embedchannel.VerifySessionSig(ch.PublishToken, chID, convID, sig) {
		apperror.WriteHTTP(w, apperror.Unauthorized("invalid_embed_session", "invalid or rotated session signature"))
		return embedAuthInfo{}, sqlc.Conversation{}, false
	}
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	conv, err := h.convSvc.Get(r.Context(), wsID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return embedAuthInfo{}, sqlc.Conversation{}, false
	}
	if !conv.EmbedChannelID.Valid || uuid.UUID(conv.EmbedChannelID.Bytes) != chID {
		apperror.WriteHTTP(w, apperror.Forbidden("embed_channel_mismatch", "conversation does not belong to this embed channel"))
		return embedAuthInfo{}, sqlc.Conversation{}, false
	}
	return info, conv, true
}

// VerifySession validates a cached localStorage session handle and loads visible messages.
func (h *EmbedChannelHandler) VerifySession(w http.ResponseWriter, r *http.Request) {
	info, conv, ok := h.verifyAndLoadEmbedConv(w, r)
	if !ok {
		return
	}
	wsID := uuid.UUID(info.Channel.WorkspaceID.Bytes)
	convID := uuid.UUID(conv.ID.Bytes)
	msgs, err := h.listVisibleMessages(r.Context(), wsID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":        true,
		"conversation": conv,
		"messages":     msgs,
	})
}

// ListMessages lists visible conversation messages verified by X-Embed-Session.
func (h *EmbedChannelHandler) ListMessages(w http.ResponseWriter, r *http.Request) {
	info, conv, ok := h.verifyAndLoadEmbedConv(w, r)
	if !ok {
		return
	}
	wsID := uuid.UUID(info.Channel.WorkspaceID.Bytes)
	convID := uuid.UUID(conv.ID.Bytes)
	msgs, err := h.listVisibleMessages(r.Context(), wsID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": conv,
		"messages":     msgs,
	})
}

func (h *EmbedChannelHandler) listVisibleMessages(ctx context.Context, wsID, convID uuid.UUID) ([]any, error) {
	allMsgs, err := h.convSvc.ListMessages(ctx, wsID, convID)
	if err != nil {
		return nil, err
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
	return visible, nil
}

// SendMessage appends a visitor message verified by X-Embed-Session, streams AG-UI SSE events,
// and triggers signed Embed Channel webhooks.
func (h *EmbedChannelHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	info, conv, ok := h.verifyAndLoadEmbedConv(w, r)
	if !ok {
		return
	}
	var req struct {
		Content string         `json:"content"`
		Card    map[string]any `json:"card,omitempty"`
		Context map[string]any `json:"context,omitempty"`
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

	ch := info.Channel
	chID := uuid.UUID(ch.ID.Bytes)
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	convID := uuid.UUID(conv.ID.Bytes)
	visitorID := uuid.UUID(conv.VisitorID.Bytes)

	visitor, _ := h.queries.GetVisitorByID(r.Context(), sqlc.GetVisitorByIDParams{
		ID:          conv.VisitorID,
		WorkspaceID: ch.WorkspaceID,
	})

	meta := map[string]any{
		"embed_channel_id": chID.String(),
	}
	if req.Card != nil {
		meta["card"] = req.Card
	}
	if len(req.Context) > 0 {
		meta["host_context"] = req.Context
	}
	if _, err := h.convSvc.AppendMessage(r.Context(), wsID, convID, "visitor", visitorID.String(), req.Content, meta); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	var activeProfile *opspro.AgentProfile
	if h.opsProSvc != nil {
		if ch.AgentProfileID.Valid {
			if prof, pErr := h.opsProSvc.ResolveAgentProfileByID(r.Context(), wsID, uuid.UUID(ch.AgentProfileID.Bytes)); pErr == nil && prof != nil {
				activeProfile = prof
			}
		}
		if activeProfile == nil {
			if prof, pErr := h.opsProSvc.ResolveAgentProfile(r.Context(), wsID, conv.SkillGroupSlug); pErr == nil {
				activeProfile = prof
			}
		}
	}
	profileMemoryEnabled := activeProfile == nil || activeProfile.MemoryEnabled
	if h.memorySvc != nil {
		go h.memorySvc.OnVisitorMessage(context.Background(), wsID, convID, visitorID, req.Content, profileMemoryEnabled)
	}
	if h.broker != nil {
		_ = h.broker.PublishWorkspace(r.Context(), wsID, realtime.Event{
			Type:           "VISITOR_MESSAGE",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"role":             "visitor",
				"content":          req.Content,
				"embed_channel_id": chID.String(),
				"timestamp":        time.Now().UnixMilli(),
			},
		})
	}

	h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
		Type:           "message_sent",
		ChannelID:      chID.String(),
		ConversationID: convID.String(),
		Query:          req.Content,
		Payload:        req.Context,
	})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	runID := uuid.NewString()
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

	if h.handoffSvc != nil {
		triggerMatched, hitProfileTrigger := opspro.MatchesHandoffTrigger(activeProfile, req.Content)
		if handoff.IsExplicitHumanRequest(req.Content) || hitProfileTrigger {
			if h.runRegistry != nil {
				h.runRegistry.Cancel(r.Context(), convID, "handoff_requested")
			}
			reason := "visitor_requested_human"
			nextStep := "访客主动要求人工服务，请坐席尽快接待。"
			if hitProfileTrigger {
				reason = "agent_profile_handoff_trigger:" + triggerMatched
			}
			pkg, hErr := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
				WorkspaceID:       wsID,
				ConversationID:    convID,
				Reason:            reason,
				Intent:            req.Content,
				VerifiedEntities:  map[string]any{"buyer_external_id": visitor.ExternalID, "embed_channel_id": chID.String()},
				ActionsTaken:      []string{"embed_channel_handoff"},
				SuggestedNextStep: nextStep,
			})
			if hErr != nil {
				emit(assistant.AGUIEvent{Type: "RUN_ERROR", ThreadID: convID.String(), Message: hErr.Error(), Timestamp: time.Now().UnixMilli()})
				return
			}
			h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
				Type:           "handoff_created",
				ChannelID:      chID.String(),
				ConversationID: convID.String(),
				Reason:         pkg.Reason,
				Query:          req.Content,
			})
			emit(assistant.AGUIEvent{
				Type:      "CUSTOM",
				ThreadID:  convID.String(),
				Name:      "HANDOFF_CREATED",
				Value:     map[string]any{"handoff_package_id": uuid.UUID(pkg.ID.Bytes).String(), "reason": pkg.Reason},
				Timestamp: time.Now().UnixMilli(),
			})
			emit(assistant.AGUIEvent{Type: "RUN_FINISHED", ThreadID: convID.String(), Timestamp: time.Now().UnixMilli()})
			return
		}
	}

	if h.runRegistry != nil {
		h.runRegistry.Cancel(r.Context(), convID, "superseded_by_new_message")
	}
	runCtx := r.Context()
	if h.runRegistry != nil {
		var cleanup func()
		runCtx, cleanup = h.runRegistry.Register(r.Context(), convID, runID)
		defer cleanup()
	}

	var instructions string
	if h.settingsSvc != nil {
		if wsCfg, sErr := h.settingsSvc.Get(r.Context(), wsID); sErr == nil && strings.TrimSpace(wsCfg.SystemPrompt) != "" {
			instructions = wsCfg.SystemPrompt
		}
	}
	var allowedTools []string
	if activeProfile != nil {
		if strings.TrimSpace(activeProfile.SystemPrompt) != "" {
			if instructions != "" {
				instructions += "\n\n[Active Agent Profile: " + activeProfile.Name + "]\n" + activeProfile.SystemPrompt
			} else {
				instructions = activeProfile.SystemPrompt
			}
		}
		if len(activeProfile.AllowedTools) > 0 {
			allowedTools = activeProfile.AllowedTools
		}
	}
	var kbCategories []string
	var profileSlug string
	if activeProfile != nil {
		kbCategories = activeProfile.KBCategories
		profileSlug = activeProfile.Slug
	}
	if len(req.Context) > 0 {
		if ctxBytes, mErr := json.Marshal(req.Context); mErr == nil {
			instructions += "\n\n<host_context>\n" + string(ctxBytes) + "\n</host_context>"
		}
	}

	var replyBuf strings.Builder
	handoffSent := false
	approvalSent := false
	for evt, streamErr := range h.engine.RunStream(runCtx, assistant.RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		VisitorID:        visitorID,
		BuyerExternalID:  visitor.ExternalID,
		UserMessage:      req.Content,
		AllowedTools:     allowedTools,
		KBCategories:     kbCategories,
		AgentProfileSlug: profileSlug,
		Instructions:     instructions,
		MemoryEnabled:    &profileMemoryEnabled,
	}) {
		emit(evt)
		switch evt.Type {
		case "TEXT_MESSAGE_CONTENT":
			replyBuf.WriteString(evt.Delta)
		case "CUSTOM":
			if evt.Name == "HANDOFF_CREATED" && !handoffSent {
				handoffSent = true
				h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
					Type:           "handoff_created",
					ChannelID:      chID.String(),
					ConversationID: convID.String(),
					Reason:         fmt.Sprint(evt.Value["reason"]),
					Query:          req.Content,
				})
			}
			if evt.Name == "APPROVAL_REQUIRED" && !approvalSent {
				approvalSent = true
				h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
					Type:           "approval_requested",
					ChannelID:      chID.String(),
					ConversationID: convID.String(),
					Payload:        evt.Value,
				})
			}
		}
		if streamErr != nil {
			break
		}
	}

	if text := strings.TrimSpace(replyBuf.String()); text != "" {
		h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
			Type:           "message_received",
			ChannelID:      chID.String(),
			ConversationID: convID.String(),
			Content:        text,
		})
	}
}

// RequestHandoff triggers human escalation from an authenticated Embed Channel session.
func (h *EmbedChannelHandler) RequestHandoff(w http.ResponseWriter, r *http.Request) {
	info, conv, ok := h.verifyAndLoadEmbedConv(w, r)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	reason := cmp.Or(strings.TrimSpace(req.Reason), "嵌入访客点击转人工客服")
	ch := info.Channel
	chID := uuid.UUID(ch.ID.Bytes)
	wsID := uuid.UUID(ch.WorkspaceID.Bytes)
	convID := uuid.UUID(conv.ID.Bytes)

	if h.runRegistry != nil {
		h.runRegistry.Cancel(r.Context(), convID, "handoff_requested")
	}
	pkg, err := h.handoffSvc.Escalate(r.Context(), handoff.EscalateInput{
		WorkspaceID:       wsID,
		ConversationID:    convID,
		Reason:            "embed_visitor_handoff",
		Intent:            reason,
		VerifiedEntities:  map[string]any{"embed_channel_id": chID.String()},
		ActionsTaken:      []string{"embed_visitor_handoff"},
		SuggestedNextStep: "嵌入渠道访客主动申请转人工，请坐席接管处理。",
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	h.svc.Webhooks().DispatchAsync(ch.WebhookUrl, ch.WebhookSecret, embedchannel.WebhookEvent{
		Type:           "handoff_created",
		ChannelID:      chID.String(),
		ConversationID: convID.String(),
		Reason:         reason,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "human_handling",
		"handoff_package": pkg,
	})
}

func requestEmbedOrigin(r *http.Request) string {
	if o := strings.TrimSpace(r.Header.Get("Origin")); o != "" {
		return o
	}
	ref := strings.TrimSpace(r.Header.Get("Referer"))
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func isSameOriginEmbedRequest(r *http.Request, origin string) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "same-origin") {
		return true
	}
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.TrimSpace(r.Host)
	return host != "" && strings.EqualFold(u.Host, host)
}

func extractRequestIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		ip, _, _ := strings.Cut(fwd, ",")
		if trimmed := strings.TrimSpace(ip); trimmed != "" {
			return trimmed
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
