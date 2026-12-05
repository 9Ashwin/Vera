package handlers

import (
	"cmp"
	"context"
	"encoding/json"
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
	"github.com/9Ashwin/vera/internal/handlers/widgetsdk"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/provision"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Phase4Handler exposes multimodal attachments, embed widget SDK, settings center,
// multi-channel webhook adapter, visitor long-term memories, automations, and multi-workspace switching.
type Phase4Handler struct {
	queries              *sqlc.Queries
	authSvc              *auth.Service
	attachSvc            *attachments.Service
	settingsSvc          *settings.Service
	memorySvc            *memory.Service
	automationSvc        *automation.Service
	provisioner          *provision.Provisioner
	convSvc              *conversation.Service
	channelRegistry      *channel.Registry
	dedupStore           *channel.DedupStore
	outboxSvc            *channel.OutboxService
	imManager            *channel.IMManager
	visitorAppURL        string
	wecomKFURL           string
	onOperatorOnline     func(workspaceID uuid.UUID)
	approvalNotifyTester func(ctx context.Context, ch sqlc.Channel, actorName string) error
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

// SetWeComKFURL configures the optional public WeCom Customer Service entry URL returned in widget config.
func (h *Phase4Handler) SetWeComKFURL(url string) {
	h.wecomKFURL = strings.TrimSpace(url)
}

// SetApprovalNotifyTester registers a synchronous test-card sender for Feishu / Lark approval notifications.
func (h *Phase4Handler) SetApprovalNotifyTester(fn func(ctx context.Context, ch sqlc.Channel, actorName string) error) {
	h.approvalNotifyTester = fn
}

func NewPhase4Handler(
	queries *sqlc.Queries,
	authSvc *auth.Service,
	attachSvc *attachments.Service,
	settingsSvc *settings.Service,
	memorySvc *memory.Service,
	automationSvc *automation.Service,
	provisioner *provision.Provisioner,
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
		provisioner:   provisioner,
		convSvc:       convSvc,
		visitorAppURL: strings.TrimRight(cmp.Or(visitorAppURL, "http://127.0.0.1:5173"), "/"),
	}
}

// --- 1. Multimodal Image Attachments ---

func (h *Phase4Handler) UploadVisitorAttachment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	filename, raw, err := readUploadedImage(r, attachments.MaxUploadBytes, "上传表单解析失败", "请选择图片文件")
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	var convPtr *uuid.UUID
	if cid := strings.TrimSpace(r.FormValue("conversation_id")); cid != "" {
		if parsed, err := uuid.Parse(cid); err == nil {
			convPtr = &parsed
		}
	}

	uploaded, err := h.attachSvc.StoreImage(r.Context(), p.WorkspaceID, convPtr, "visitor", p.SubjectID.String(), filename, raw)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, uploaded)
}

// UploadDeskAttachment stores an operator-uploaded image attachment without invoking vision inference.
func (h *Phase4Handler) UploadDeskAttachment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	filename, raw, err := readUploadedImage(r, attachments.MaxUploadBytes, "上传表单解析失败", "请选择图片文件")
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}

	var convPtr *uuid.UUID
	if cid := strings.TrimSpace(r.FormValue("conversation_id")); cid != "" {
		if parsed, err := uuid.Parse(cid); err == nil {
			convPtr = &parsed
		}
	}

	uploaded, err := h.attachSvc.StoreImage(r.Context(), p.WorkspaceID, convPtr, "operator", p.SubjectID.String(), filename, raw)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, uploaded)
}

func readUploadedImage(r *http.Request, maxBytes int64, multipartMsg, missingMsg string) (string, []byte, error) {
	if err := r.ParseMultipartForm(attachments.MaxUploadBytes + (1 << 20)); err != nil {
		return "", nil, apperror.BadRequest("invalid_multipart", multipartMsg)
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return "", nil, apperror.BadRequest("missing_file", missingMsg)
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return "", nil, apperror.Internal("read image", err)
	}
	return header.Filename, raw, nil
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
		"wecom_kf_url":    h.wecomKFURL,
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

// --- 4. Multi-Channel & Webhook handlers live in channel_webhook.go ---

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
		Name   string `json:"name"`
		Slug   string `json:"slug"`
		Locale string `json:"locale"`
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
	if h.provisioner != nil {
		_ = h.provisioner.Provision(r.Context(), wsID, provision.Options{
			Locale:    req.Locale,
			BrandName: ws.Name,
		})
	}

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
	filename, raw, err := readUploadedImage(r, 4<<20, "头像上传失败", "请选择头像图片")
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	uploaded, err := h.attachSvc.StoreImage(r.Context(), p.WorkspaceID, nil, "operator", p.SubjectID.String(), filename, raw)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": uploaded.URL})
}
