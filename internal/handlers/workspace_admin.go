package handlers

import (
	"cmp"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/provision"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// --- Scheduled Automation Rules ---

func (h *WorkspaceSuiteHandler) ListAutomations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	rows, err := h.automationSvc.ListRules(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rows})
}

func (h *WorkspaceSuiteHandler) CreateAutomationRule(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) ToggleAutomation(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) RunAutomationNow(w http.ResponseWriter, r *http.Request) {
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

// --- Multi-Workspace / Multi-Store Switching ---

func (h *WorkspaceSuiteHandler) ListWorkspaces(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) CreateWorkspace(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) SwitchWorkspace(w http.ResponseWriter, r *http.Request) {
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

// --- Operator Profile & Custom Avatar Upload ---

func (h *WorkspaceSuiteHandler) GetOperatorProfile(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) UpdateOperatorProfile(w http.ResponseWriter, r *http.Request) {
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

func (h *WorkspaceSuiteHandler) UploadDeskAvatar(w http.ResponseWriter, r *http.Request) {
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
