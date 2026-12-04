package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/fallback"
	"github.com/9Ashwin/vera/internal/handlers/widgetsdk"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Phase4Handler exposes multimodal attachments, embed widget SDK, settings center,
// multi-channel webhook adapter, visitor long-term memories, automations, and multi-workspace switching.
type Phase4Handler struct {
	queries          *sqlc.Queries
	authSvc          *auth.Service
	attachSvc        *attachments.Service
	settingsSvc      *settings.Service
	memorySvc        *memory.Service
	automationSvc    *automation.Service
	knowledgeSvc     *knowledge.Service
	fallbackSvc      *fallback.Service
	convSvc          *conversation.Service
	channelRegistry  *channel.Registry
	dedupStore       *channel.DedupStore
	outboxSvc        *channel.OutboxService
	imManager        *channel.IMManager
	visitorAppURL    string
	onOperatorOnline func(workspaceID uuid.UUID)
}

// ConfigureChannels wires the Vera 2.0 channel adapter registry, inbound deduplicator, and durable outbox.
func (h *Phase4Handler) ConfigureChannels(reg *channel.Registry, dedup *channel.DedupStore, outbox *channel.OutboxService) {
	h.channelRegistry = reg
	h.dedupStore = dedup
	h.outboxSvc = outbox
}

// ConfigureIMManager wires the live IM supervisor & unified turn handler for webhook + WebSocket execution and status reporting.
func (h *Phase4Handler) ConfigureIMManager(m *channel.IMManager) {
	h.imManager = m
}

// SetOperatorOnlineHook registers an ACD queue-drain callback invoked when an operator becomes online.
func (h *Phase4Handler) SetOperatorOnlineHook(fn func(workspaceID uuid.UUID)) {
	h.onOperatorOnline = fn
}

func NewPhase4Handler(
	queries *sqlc.Queries,
	authSvc *auth.Service,
	attachSvc *attachments.Service,
	settingsSvc *settings.Service,
	memorySvc *memory.Service,
	automationSvc *automation.Service,
	knowledgeSvc *knowledge.Service,
	fallbackSvc *fallback.Service,
	convSvc *conversation.Service,
	visitorAppURL string,
) *Phase4Handler {
	return &Phase4Handler{
		queries:       queries,
		authSvc:       authSvc,
		attachSvc:     attachSvc,
		settingsSvc:   settingsSvc,
		memorySvc:     memorySvc,
		automationSvc: automationSvc,
		knowledgeSvc:  knowledgeSvc,
		fallbackSvc:   fallbackSvc,
		convSvc:       convSvc,
		visitorAppURL: strings.TrimRight(cmp.Or(visitorAppURL, "http://127.0.0.1:5173"), "/"),
	}
}

// --- 1. Multimodal Image Attachments ---

func (h *Phase4Handler) UploadVisitorAttachment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := r.ParseMultipartForm(attachments.MaxUploadBytes + (1 << 20)); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_multipart", "上传表单解析失败"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_file", "请选择图片文件"))
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, attachments.MaxUploadBytes+1))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("read image", err))
		return
	}

	var convPtr *uuid.UUID
	if cid := strings.TrimSpace(r.FormValue("conversation_id")); cid != "" {
		if parsed, err := uuid.Parse(cid); err == nil {
			convPtr = &parsed
		}
	}

	var visionOverride *attachments.VisionConfig
	if wsRaw, err := h.settingsSvc.GetRaw(r.Context(), p.WorkspaceID); err == nil {
		visionOverride = &attachments.VisionConfig{
			BaseURL: wsRaw.LlmBaseUrl,
			APIKey:  wsRaw.LlmApiKey,
			Model:   cmp.Or(wsRaw.VisionModel, wsRaw.PrimaryModel),
		}
	}

	uploaded, err := h.attachSvc.UploadImage(r.Context(), p.WorkspaceID, convPtr, "visitor", p.SubjectID.String(), header.Filename, raw, visionOverride)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, uploaded)
}

func (h *Phase4Handler) ServeAttachment(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "附件编号无效"))
		return
	}
	row, raw, err := h.attachSvc.GetFile(r.Context(), id)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	w.Header().Set("Content-Type", row.MimeType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(raw)
}

// --- 2. Public Embed Widget Config & SDK Script (/widget.js) ---

func (h *Phase4Handler) GetPublicWidgetConfig(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("workspace")
	cfg, resolvedSlug, err := h.settingsSvc.GetByWorkspaceSlug(r.Context(), slug)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":       resolvedSlug,
		"brand_name":      cfg.BrandName,
		"primary_color":   cfg.PrimaryColor,
		"welcome_message": cfg.WelcomeMessage,
		"quick_prompts":   cfg.QuickPrompts,
		"widget_enabled":  cfg.WidgetEnabled,
		"widget_position": cfg.WidgetPosition,
		"bot_avatar_url":  cfg.BotAvatarURL,
		"visitor_app_url": h.visitorAppURL,
	})
}

// ServeWidgetJS serves the canonical standalone Vera Embed Widget SDK (/vera-widget.js).
func (h *Phase4Handler) ServeWidgetJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(widgetsdk.Script)
}

// --- 3. Workspace Settings Center ---

func (h *Phase4Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	dto, err := h.settingsSvc.Get(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	ws, _ := h.queries.GetWorkspaceByID(r.Context(), pgtype.UUID{Bytes: p.WorkspaceID, Valid: true})
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":        dto,
		"workspace_slug":  cmp.Or(ws.Slug, "default"),
		"visitor_app_url": h.visitorAppURL,
	})
}

func (h *Phase4Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req settings.UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	dto, err := h.settingsSvc.Update(r.Context(), p, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": dto})
}

func (h *Phase4Handler) TestModelConnection(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		BaseURL string `json:"llm_base_url"`
		APIKey  string `json:"llm_api_key"`
		Model   string `json:"primary_model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	latency, model, err := h.settingsSvc.TestModelConnection(r.Context(), p.WorkspaceID, req.BaseURL, req.APIKey, req.Model)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"latency_ms": latency,
			"message":    err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"latency_ms": latency,
		"model":      model,
		"message":    fmt.Sprintf("连接成功（%dms）", latency),
	})
}

func (h *Phase4Handler) TestToolServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	latency, statusCode, err := h.settingsSvc.TestExternalEndpoint(r.Context(), req.Endpoint)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         false,
			"latency_ms": latency,
			"message":    "连接失败：" + err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          statusCode < 500,
		"status_code": statusCode,
		"latency_ms":  latency,
		"message":     fmt.Sprintf("服务可达（状态 %d，%dms）", statusCode, latency),
	})
}

// --- 4. Multi-Channel Adapters & Inbound Webhook ---

type channelWithRuntimeStatus struct {
	sqlc.Channel
	RuntimeStatus *channel.IMChannelRuntimeStatus `json:"runtime_status,omitzero"`
}

func (h *Phase4Handler) ListChannels(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.settingsSvc.ListChannels(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager == nil {
		writeJSON(w, http.StatusOK, map[string]any{"channels": rows})
		return
	}
	out := make([]channelWithRuntimeStatus, 0, len(rows))
	for _, row := range rows {
		st := h.imManager.Status(uuid.UUID(row.ID.Bytes))
		out = append(out, channelWithRuntimeStatus{
			Channel:       row,
			RuntimeStatus: &st,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": out})
}

func (h *Phase4Handler) CreateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Kind   string         `json:"kind"`
		Name   string         `json:"name"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.CreateChannel(r.Context(), p, req.Kind, req.Name, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Phase4Handler) UpdateChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	var req struct {
		Name   string         `json:"name"`
		Status string         `json:"status"`
		Config map[string]any `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.settingsSvc.UpdateChannel(r.Context(), p, id, req.Name, req.Status, req.Config)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.ReloadChannel(context.Background(), row)
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Phase4Handler) DeleteChannel(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	if err := h.settingsSvc.DeleteChannel(r.Context(), p, id); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.imManager != nil {
		h.imManager.StopChannel(id)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// HandleChannelWebhook receives normalized inbound messages from Feishu / WeCom / WeCom KF / WeChat MP / Generic Webhook
// via internal/channel.Registry + DedupStore, routes them into the workspace Conversation Queue + AI Assistant,
// and durably enqueues outbound channel replies via OutboxService.
func (h *Phase4Handler) HandleChannelWebhook(w http.ResponseWriter, r *http.Request) {
	chID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "渠道编号无效"))
		return
	}
	ch, err := h.settingsSvc.GetChannel(r.Context(), chID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if ch.Status != "active" {
		apperror.WriteHTTP(w, apperror.Forbidden("channel_paused", "该接入渠道已暂停"))
		return
	}

	var rawBody []byte
	if r.Method != http.MethodGet {
		rawBody, err = io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			apperror.WriteHTTP(w, apperror.BadRequest("read_body_failed", "读取消息体失败"))
			return
		}
	}

	// Verify X-Channel-Secret header or JSON "secret" when configured on the channel (skip for GET callback URL verification).
	if r.Method != http.MethodGet && ch.WebhookSecret != "" {
		providedSecret := strings.TrimSpace(r.Header.Get("X-Channel-Secret"))
		if providedSecret == "" {
			var secretEnvelope struct {
				Secret string `json:"secret"`
			}
			if json.Unmarshal(rawBody, &secretEnvelope) == nil {
				providedSecret = strings.TrimSpace(secretEnvelope.Secret)
			}
		}
		if providedSecret != "" && providedSecret != ch.WebhookSecret {
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_secret", "渠道密钥校验失败"))
			return
		}
	}

	chCfg, err := channel.ParseChannelConfig(ch.Config)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("parse channel config", err))
		return
	}

	reg := h.channelRegistry
	if reg == nil {
		reg = channel.NewRegistry(nil)
	}
	adapter, ok := reg.Get(ch.Kind)
	if !ok {
		adapter, _ = reg.Get(channel.TypeWebhook)
	}

	headers := r.Header.Clone()
	q := r.URL.Query()
	if v := strings.TrimSpace(q.Get("msg_signature")); v != "" {
		headers.Set("X-WeCom-Msg-Signature", v)
	}
	if v := strings.TrimSpace(q.Get("timestamp")); v != "" {
		headers.Set("X-WeCom-Timestamp", v)
	}
	if v := strings.TrimSpace(q.Get("nonce")); v != "" {
		headers.Set("X-WeCom-Nonce", v)
	}
	if v := strings.TrimSpace(q.Get("echostr")); v != "" {
		headers.Set("X-WeCom-EchoStr", v)
	}

	parseRes, parseErr := adapter.ParseWebhook(r.Context(), chCfg, headers, rawBody)
	if parseErr != nil {
		switch {
		case errors.Is(parseErr, channel.ErrInvalidVerificationToken):
			apperror.WriteHTTP(w, apperror.Unauthorized("invalid_token", "渠道校验令牌无效"))
		case errors.Is(parseErr, channel.ErrEmptyMessage):
			apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		default:
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_payload", "消息体格式无效"))
		}
		return
	}

	// Handle platform URL verification challenge (Feishu, WeCom, WeChat MP, Webhook).
	if len(parseRes.ChallengeResponse) > 0 {
		w.Header().Set("Content-Type", cmp.Or(parseRes.ChallengeContentType, "application/json; charset=utf-8"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(parseRes.ChallengeResponse)
		return
	}

	// Ignore non-message callbacks (e.g., Feishu app echoes, WeCom KF sync triggers).
	if len(parseRes.Messages) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ignored",
			"channel_kind": ch.Kind,
			"sync_trigger": parseRes.SyncTrigger,
			"reply":        "",
		})
		return
	}

	inMsg := parseRes.Messages[0]
	msgText := strings.TrimSpace(inMsg.Text)
	if msgText == "" {
		apperror.WriteHTTP(w, apperror.BadRequest("empty_message", "消息内容不能为空"))
		return
	}

	// Deduplicate redelivered external webhook events via channel_inbound_dedup.
	if h.dedupStore != nil && strings.TrimSpace(inMsg.ExternalEventID) != "" {
		isNew, dedupErr := h.dedupStore.CheckAndRecord(r.Context(), ch.ID, inMsg.ExternalEventID)
		if dedupErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("dedup channel webhook", dedupErr))
			return
		}
		if !isNew {
			writeJSON(w, http.StatusOK, map[string]any{
				"status":       "duplicate",
				"duplicate":    true,
				"channel_kind": ch.Kind,
				"event_id":     inMsg.ExternalEventID,
				"reply":        "",
			})
			return
		}
	}

	if h.imManager == nil {
		apperror.WriteHTTP(w, apperror.Internal("im_manager_unavailable", errors.New("IM manager is not initialized")))
		return
	}
	res, err := h.imManager.HandleWebhookMessage(r.Context(), ch, chCfg, inMsg)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if res.RoutedToOperator {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id":    res.ConversationID,
			"channel_kind":       ch.Kind,
			"routed_to_operator": true,
			"reply":              "",
		})
		return
	}
	if res.Superseded {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversation_id": res.ConversationID,
			"channel_kind":    ch.Kind,
			"superseded":      true,
			"reply":           "",
		})
		return
	}

	resp := map[string]any{
		"conversation_id": res.ConversationID,
		"channel_kind":    ch.Kind,
		"reply":           res.Reply,
	}
	if res.OutboxID != "" {
		resp["outbox_id"] = res.OutboxID
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- 5. Visitor Long-Term Memories ---

func (h *Phase4Handler) ListConversationMemories(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	includeHistory := r.URL.Query().Get("include_history") == "true" || r.URL.Query().Get("include_history") == "1"
	bundle, err := h.memorySvc.ListBundle(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), includeHistory)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (h *Phase4Handler) AddConversationMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Category  string `json:"category"`
		Content   string `json:"content"`
		MemoryKey string `json:"memory_key"`
		Tier      string `json:"tier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	item, err := h.memorySvc.AddGoverned(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), memory.AddMemoryInput{
		Category:  req.Category,
		Content:   req.Content,
		Source:    "operator",
		MemoryKey: req.MemoryKey,
		Tier:      req.Tier,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *Phase4Handler) UpdateVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	var req memory.UpdateMemoryInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	item, err := h.memorySvc.Update(r.Context(), p.WorkspaceID, memID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Phase4Handler) ApproveVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	item, err := h.memorySvc.Approve(r.Context(), p.WorkspaceID, memID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Phase4Handler) RejectVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	if err := h.memorySvc.Reject(r.Context(), p.WorkspaceID, memID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
}

func (h *Phase4Handler) DeleteVisitorMemory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	memID, err := uuid.Parse(chi.URLParam(r, "memoryId"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "记忆编号无效"))
		return
	}
	if err := h.memorySvc.Delete(r.Context(), p.WorkspaceID, memID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Phase4Handler) UpdateVisitorMemoryState(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	st, err := h.memorySvc.SetVisitorEnabled(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), req.Enabled)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"visitor_id": uuid.UUID(conv.VisitorID.Bytes).String(),
		"enabled":    st.Enabled,
		"generation": st.Generation,
	})
}

func (h *Phase4Handler) ClearConversationMemories(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	convID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "会话编号无效"))
		return
	}
	conv, err := h.convSvc.Get(r.Context(), p.WorkspaceID, convID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	gen, err := h.memorySvc.ClearVisitorMemories(r.Context(), p.WorkspaceID, uuid.UUID(conv.VisitorID.Bytes), string(p.Kind), p.SubjectID.String())
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "cleared",
		"generation": gen,
	})
}

// --- 6. Scheduled Automation Rules ---

func (h *Phase4Handler) ListAutomations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.automationSvc.ListRules(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rows})
}

func (h *Phase4Handler) CreateAutomationRule(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req automation.CreateEventRuleInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.automationSvc.CreateEventRule(r.Context(), p.WorkspaceID, req)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Phase4Handler) ToggleAutomation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "规则编号无效"))
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	row, err := h.automationSvc.ToggleRule(r.Context(), p.WorkspaceID, id, req.Enabled)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Phase4Handler) RunAutomationNow(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "规则编号无效"))
		return
	}
	row, err := h.automationSvc.RunRuleNow(r.Context(), p.WorkspaceID, id)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// --- 7. Multi-Workspace / Multi-Store Switching ---

func (h *Phase4Handler) ListWorkspaces(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	list, err := h.authSvc.ListOperatorWorkspaces(r.Context(), p.SubjectID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspaces":           list,
		"current_workspace_id": p.WorkspaceID.String(),
	})
}

func (h *Phase4Handler) CreateWorkspace(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	ws, err := h.authSvc.CreateWorkspace(r.Context(), p, req.Name, req.Slug)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	wsID := uuid.UUID(ws.ID.Bytes)
	_ = h.settingsSvc.EnsureDefaults(r.Context(), wsID, ws.Name)
	_ = h.knowledgeSvc.SeedDefaultPolicies(r.Context(), wsID)
	_ = h.fallbackSvc.SeedDefaultRules(r.Context(), wsID)
	_ = h.automationSvc.SeedDefaultRules(r.Context(), wsID)

	writeJSON(w, http.StatusCreated, ws)
}

func (h *Phase4Handler) SwitchWorkspace(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "工作空间编号无效"))
		return
	}
	pair, err := h.authSvc.SwitchWorkspace(r.Context(), p, targetID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

// --- 8. Operator Profile & Custom Avatar Upload ---

func (h *Phase4Handler) GetOperatorProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	row, err := h.queries.GetOperatorProfile(r.Context(), pgtype.UUID{Bytes: p.SubjectID, Valid: true})
	if err != nil {
		apperror.WriteHTTP(w, apperror.NotFound("operator_not_found", "坐席账号不存在"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   uuid.UUID(row.ID.Bytes).String(),
		"email":                row.Email,
		"name":                 row.Name,
		"role":                 row.Role,
		"avatar_url":           cmp.Or(row.AvatarUrl, "preset:agent-luna"),
		"status":               cmp.Or(row.Status, "online"),
		"max_concurrent_chats": row.MaxConcurrentChats,
		"skill_groups":         row.SkillGroups,
		"wecom_userid":         row.WecomUserid,
		"feishu_open_id":       row.FeishuOpenID,
	})
}

func (h *Phase4Handler) UpdateOperatorProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Name         string  `json:"name"`
		AvatarURL    string  `json:"avatar_url"`
		Status       string  `json:"status"`
		WecomUserID  *string `json:"wecom_userid"`
		FeishuOpenID *string `json:"feishu_open_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	status := req.Status
	switch status {
	case "online", "busy", "away":
	default:
		status = "online"
	}
	row, err := h.queries.UpdateOperatorProfile(r.Context(), sqlc.UpdateOperatorProfileParams{
		ID:        pgtype.UUID{Bytes: p.SubjectID, Valid: true},
		Name:      cmp.Or(strings.TrimSpace(req.Name), p.Name),
		AvatarUrl: strings.TrimSpace(req.AvatarURL),
		Status:    status,
	})
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("update operator profile", err))
		return
	}
	wecomUserID := row.WecomUserid
	feishuOpenID := row.FeishuOpenID
	if req.WecomUserID != nil || req.FeishuOpenID != nil {
		if req.WecomUserID != nil {
			wecomUserID = strings.TrimSpace(*req.WecomUserID)
		}
		if req.FeishuOpenID != nil {
			feishuOpenID = strings.TrimSpace(*req.FeishuOpenID)
		}
		if imRow, imErr := h.queries.UpdateOperatorIMAccounts(r.Context(), sqlc.UpdateOperatorIMAccountsParams{
			ID:           pgtype.UUID{Bytes: p.SubjectID, Valid: true},
			WecomUserid:  wecomUserID,
			FeishuOpenID: feishuOpenID,
		}); imErr == nil {
			wecomUserID = imRow.WecomUserid
			feishuOpenID = imRow.FeishuOpenID
		}
	}
	if status == "online" && h.onOperatorOnline != nil {
		go h.onOperatorOnline(p.WorkspaceID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   uuid.UUID(row.ID.Bytes).String(),
		"email":                row.Email,
		"name":                 row.Name,
		"role":                 row.Role,
		"avatar_url":           cmp.Or(row.AvatarUrl, "preset:agent-luna"),
		"status":               cmp.Or(row.Status, "online"),
		"max_concurrent_chats": row.MaxConcurrentChats,
		"skill_groups":         row.SkillGroups,
		"wecom_userid":         wecomUserID,
		"feishu_open_id":       feishuOpenID,
	})
}

func (h *Phase4Handler) UploadDeskAvatar(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := r.ParseMultipartForm(attachments.MaxUploadBytes + (1 << 20)); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_multipart", "头像上传失败"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("missing_file", "请选择头像图片"))
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20))
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("read avatar", err))
		return
	}
	uploaded, err := h.attachSvc.UploadImage(r.Context(), p.WorkspaceID, nil, "operator", p.SubjectID.String(), header.Filename, raw, nil)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": uploaded.URL})
}
