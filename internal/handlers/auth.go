package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// AuthHandler exposes Operator auth, isolated sandbox provisioning, Visitor token issuance, API keys, and audit logs.
type AuthHandler struct {
	svc           *auth.Service
	sandboxSeeder func(ctx context.Context, wsID uuid.UUID, locale string) error
}

func NewAuthHandler(svc *auth.Service) *AuthHandler {
	return &AuthHandler{svc: svc}
}

// SetSandboxSeeder registers the callback that populates an isolated sandbox workspace with fresh showcase data.
func (h *AuthHandler) SetSandboxSeeder(fn func(ctx context.Context, wsID uuid.UUID, locale string) error) {
	h.sandboxSeeder = fn
}

// CreateSandbox provisions a brand-new isolated workspace with its own seed data, policies, profiles, and showcase dialogs.
func (h *AuthHandler) CreateSandbox(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Locale string `json:"locale"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	locale := "zh"
	if strings.EqualFold(strings.TrimSpace(req.Locale), "en") {
		locale = "en"
	}

	pair, wsID, slug, err := h.svc.CreateIsolatedSandbox(r.Context(), locale)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	if h.sandboxSeeder != nil {
		if seedErr := h.sandboxSeeder(r.Context(), wsID, locale); seedErr != nil {
			apperror.WriteHTTP(w, apperror.Internal("seed sandbox workspace", seedErr))
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"access_token":   pair.AccessToken,
		"refresh_token":  pair.RefreshToken,
		"operator":       pair.Operator,
		"workspace_slug": slug,
		"sandbox":        true,
	})
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Workspace string `json:"workspace"`
		Email     string `json:"email"`
		Password  string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pair, err := h.svc.LoginOperator(r.Context(), req.Workspace, req.Email, req.Password)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pair, err := h.svc.RefreshOperator(r.Context(), req.RefreshToken)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.svc.LogoutOperator(r.Context(), req.RefreshToken); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "authentication required"))
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *AuthHandler) IssueVisitorToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Workspace     string `json:"workspace"`
		WorkspaceSlug string `json:"workspace_slug"`
		ExternalID    string `json:"external_id"`
		DisplayName   string `json:"display_name"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	ws := req.Workspace
	if ws == "" {
		ws = req.WorkspaceSlug
	}
	res, err := h.svc.IssueVisitorToken(r.Context(), ws, req.ExternalID, req.DisplayName)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *AuthHandler) ListDemoBuyers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("workspace") == auth.GlobalWorkspaceSlug {
		writeJSON(w, http.StatusOK, map[string]any{
			"buyers": []auth.DemoBuyer{
				{ExternalID: "buyer-global-alice", DisplayName: "Alice Lin (VIP)", Description: "VIP member with delivered orders (GLB-10086 & GLB-10087)"},
				{ExternalID: "buyer-global-bob", DisplayName: "Bob Chen", Description: "Customer with an in-transit shipment (GLB-20001)"},
				{ExternalID: "buyer-global-grace", DisplayName: "Grace Zhou", Description: "Customer with a recent gift set order (GLB-40001)"},
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"buyers": auth.SeededDemoBuyers})
}

func (h *AuthHandler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	created, err := h.svc.CreateAPIKey(r.Context(), p, req.Name, req.Scopes)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *AuthHandler) ListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	keys, err := h.svc.ListAPIKeys(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (h *AuthHandler) RevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	idStr := chi.URLParam(r, "id")
	keyID, err := uuid.Parse(idStr)
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid api key id"))
		return
	}
	if err := h.svc.RevokeAPIKey(r.Context(), p, keyID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *AuthHandler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	limit := int32(50)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = int32(v)
		}
	}
	logs, err := h.svc.ListAuditLogs(r.Context(), p.WorkspaceID, limit)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_logs": logs})
}
