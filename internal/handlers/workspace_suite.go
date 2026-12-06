package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/attachments"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handlers/widgetsdk"
	"github.com/9Ashwin/vera/internal/provision"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// WorkspaceSuiteHandler exposes multimodal attachments, embed widget SDK, settings center,
// multi-channel webhook adapter, automations, and multi-workspace switching.
type WorkspaceSuiteHandler struct {
	queries              *sqlc.Queries
	authSvc              *auth.Service
	attachSvc            *attachments.Service
	settingsSvc          *settings.Service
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
func (h *WorkspaceSuiteHandler) ConfigureChannels(reg *channel.Registry, dedup *channel.DedupStore, outbox *channel.OutboxService) {
	h.channelRegistry = reg
	h.dedupStore = dedup
	h.outboxSvc = outbox
}

// ConfigureIMManager wires the live IM supervisor & unified turn handler for webhook + WebSocket execution and status reporting.
func (h *WorkspaceSuiteHandler) ConfigureIMManager(m *channel.IMManager) {
	h.imManager = m
}

// SetOperatorOnlineHook registers an ACD queue-drain callback invoked when an operator becomes online.
func (h *WorkspaceSuiteHandler) SetOperatorOnlineHook(fn func(workspaceID uuid.UUID)) {
	h.onOperatorOnline = fn
}

// SetWeComKFURL configures the optional public WeCom Customer Service entry URL returned in widget config.
func (h *WorkspaceSuiteHandler) SetWeComKFURL(url string) {
	h.wecomKFURL = strings.TrimSpace(url)
}

// SetApprovalNotifyTester registers a synchronous test-card sender for Feishu / Lark approval notifications.
func (h *WorkspaceSuiteHandler) SetApprovalNotifyTester(fn func(ctx context.Context, ch sqlc.Channel, actorName string) error) {
	h.approvalNotifyTester = fn
}

func NewWorkspaceSuiteHandler(
	queries *sqlc.Queries,
	authSvc *auth.Service,
	attachSvc *attachments.Service,
	settingsSvc *settings.Service,
	automationSvc *automation.Service,
	provisioner *provision.Provisioner,
	convSvc *conversation.Service,
	visitorAppURL string,
) *WorkspaceSuiteHandler {
	return &WorkspaceSuiteHandler{
		queries:       queries,
		authSvc:       authSvc,
		attachSvc:     attachSvc,
		settingsSvc:   settingsSvc,
		automationSvc: automationSvc,
		provisioner:   provisioner,
		convSvc:       convSvc,
		visitorAppURL: strings.TrimRight(cmp.Or(visitorAppURL, "http://127.0.0.1:5173"), "/"),
	}
}

// --- Multimodal Image Attachments ---

func (h *WorkspaceSuiteHandler) UploadVisitorAttachment(w http.ResponseWriter, r *http.Request) {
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
func (h *WorkspaceSuiteHandler) UploadDeskAttachment(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) ServeAttachment(w http.ResponseWriter, r *http.Request) {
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

// --- Public Embed Widget Config & SDK Script (/vera-widget.js) ---

func (h *WorkspaceSuiteHandler) GetPublicWidgetConfig(w http.ResponseWriter, r *http.Request) {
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
func (h *WorkspaceSuiteHandler) ServeWidgetJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(widgetsdk.Script)
}

// --- Workspace Settings Center ---

func (h *WorkspaceSuiteHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) TestModelConnection(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) TestToolServer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint   string `json:"endpoint"`
		AuthHeader string `json:"auth_header,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "请求格式无效"))
		return
	}
	if latency, tools, err := adkruntime.ProbeMCPServer(
		r.Context(), req.Endpoint, req.AuthHeader, h.settingsSvc.OutboundPolicy(),
	); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"mcp":        true,
			"tool_count": len(tools),
			"tools":      tools,
			"latency_ms": latency,
			"message":    fmt.Sprintf("MCP 连接成功（发现 %d 个工具，%dms）", len(tools), latency),
		})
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
