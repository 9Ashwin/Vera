package handlers

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// AuthPolicy controls public login UI capabilities and isolated sandbox anti-abuse governance.
type AuthPolicy struct {
	DemoQuickLogin    bool
	SandboxEnabled    bool
	SandboxInviteCode string
	SandboxTTLHours   int
	SandboxMaxActive  int
	SandboxMaxAITurns int
}

// AuthHandler exposes Operator auth, isolated sandbox provisioning, team member/invitation governance,
// Visitor token issuance, API keys, and audit logs.
type AuthHandler struct {
	svc           *auth.Service
	sandboxSeeder func(ctx context.Context, wsID uuid.UUID, locale string) error
	policy        AuthPolicy
	ssoSecret     string
}

func NewAuthHandler(svc *auth.Service) *AuthHandler {
	return &AuthHandler{
		svc: svc,
		policy: AuthPolicy{
			SandboxEnabled:    true,
			SandboxTTLHours:   24,
			SandboxMaxActive:  50,
			SandboxMaxAITurns: 30,
		},
	}
}

// SetPolicy configures login quick-demo visibility and sandbox anti-abuse limits.
func (h *AuthHandler) SetPolicy(p AuthPolicy) {
	h.policy = p
}

// SetSSOSecret configures the optional shared secret accepted on X-SSO-Secret for host Desk SSO ticket issuance.
func (h *AuthHandler) SetSSOSecret(secret string) {
	h.ssoSecret = strings.TrimSpace(secret)
}

// SetSandboxSeeder registers the callback that populates an isolated sandbox workspace with fresh showcase data.
func (h *AuthHandler) SetSandboxSeeder(fn func(ctx context.Context, wsID uuid.UUID, locale string) error) {
	h.sandboxSeeder = fn
}

// PublicAuthConfig returns safe login/sandbox capabilities for the frontend login screen.
func (h *AuthHandler) PublicAuthConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"demo_quick_login":      h.policy.DemoQuickLogin,
		"sandbox_enabled":       h.policy.SandboxEnabled,
		"sandbox_requires_code": h.policy.SandboxInviteCode != "",
		"sandbox_ttl_hours":     h.policy.SandboxTTLHours,
		"sandbox_max_ai_turns":  h.policy.SandboxMaxAITurns,
	})
}

// CreateSandbox provisions a brand-new isolated workspace with its own seed data, policies, profiles, and showcase dialogs.
func (h *AuthHandler) CreateSandbox(w http.ResponseWriter, r *http.Request) {
	if !h.policy.SandboxEnabled {
		apperror.WriteHTTP(w, apperror.Forbidden("sandbox_disabled", "isolated demo sandbox is disabled on this server"))
		return
	}
	var req struct {
		Locale     string `json:"locale"`
		InviteCode string `json:"invite_code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if h.policy.SandboxInviteCode != "" {
		provided := strings.TrimSpace(req.InviteCode)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(h.policy.SandboxInviteCode)) != 1 {
			apperror.WriteHTTP(w, apperror.Forbidden("invalid_invite_code", "valid sandbox invite code is required"))
			return
		}
	}

	locale := "zh"
	if strings.EqualFold(strings.TrimSpace(req.Locale), "en") {
		locale = "en"
	}

	pair, wsID, slug, err := h.svc.CreateIsolatedSandbox(r.Context(), locale, h.policy.SandboxTTLHours, h.policy.SandboxMaxActive)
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
		"ttl_hours":      h.policy.SandboxTTLHours,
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

func (h *AuthHandler) ChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pair, err := h.svc.ChangeOwnPassword(r.Context(), p, req.CurrentPassword, req.NewPassword)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}

func (h *AuthHandler) ListMembers(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	members, err := h.svc.ListMembers(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (h *AuthHandler) CreateMember(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Email    string    `json:"email"`
		Name     string    `json:"name"`
		Role     auth.Role `json:"role"`
		Password string    `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.svc.CreateMember(r.Context(), p, auth.CreateMemberInput{
		Email:    req.Email,
		Name:     req.Name,
		Role:     req.Role,
		Password: req.Password,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *AuthHandler) UpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid member id"))
		return
	}
	var req struct {
		Role auth.Role `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if err := h.svc.UpdateMemberRole(r.Context(), p, targetID, req.Role); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *AuthHandler) UpdateMemberStatus(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid member id"))
		return
	}
	var req struct {
		IsActive bool `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	if err := h.svc.SetMemberActive(r.Context(), p, targetID, req.IsActive); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "is_active": req.IsActive})
}

func (h *AuthHandler) ResetMemberPassword(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid member id"))
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tempPassword, err := h.svc.ResetMemberPassword(r.Context(), p, targetID, req.Password)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "reset",
		"temporary_password": tempPassword,
	})
}

func (h *AuthHandler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid member id"))
		return
	}
	if err := h.svc.RemoveMember(r.Context(), p, targetID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

func (h *AuthHandler) ListInvitations(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	invs, err := h.svc.ListInvitations(r.Context(), p.WorkspaceID)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invitations": invs})
}

func (h *AuthHandler) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var req struct {
		Role           auth.Role `json:"role"`
		Note           string    `json:"note"`
		MaxUses        int       `json:"max_uses"`
		ExpiresInHours int       `json:"expires_in_hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	res, err := h.svc.CreateInvitation(r.Context(), p, auth.CreateInvitationInput{
		Role:           req.Role,
		Note:           req.Note,
		MaxUses:        req.MaxUses,
		ExpiresInHours: req.ExpiresInHours,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *AuthHandler) RevokeInvitation(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	invID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid invitation id"))
		return
	}
	if err := h.svc.RevokeInvitation(r.Context(), p, invID); err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (h *AuthHandler) PreviewInvitation(w http.ResponseWriter, r *http.Request) {
	tok := chi.URLParam(r, "token")
	preview, err := h.svc.PreviewInvitation(r.Context(), tok)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *AuthHandler) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	tok := chi.URLParam(r, "token")
	var req struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pair, err := h.svc.AcceptInvitation(r.Context(), tok, req.Email, req.Name, req.Password)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, pair)
}

// IssueSSOTicket mints a 60s single-use Desk login ticket for trusted host portals.
// Authorized via X-SSO-Secret (global), X-API-Key (with *, admin, or sso:issue scope),
// or an Admin/Owner operator Bearer JWT.
func (h *AuthHandler) IssueSSOTicket(w http.ResponseWriter, r *http.Request) {
	var scopedWS uuid.UUID
	authorized := false

	if providedSecret := strings.TrimSpace(r.Header.Get("X-SSO-Secret")); providedSecret != "" && h.ssoSecret != "" {
		if subtle.ConstantTimeCompare([]byte(providedSecret), []byte(h.ssoSecret)) == 1 {
			authorized = true
		}
	}
	if !authorized {
		if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
			p, err := h.svc.AuthenticateAPIKey(r.Context(), apiKey)
			if err != nil {
				apperror.WriteHTTP(w, err)
				return
			}
			if !slices.Contains(p.Scopes, "*") && !slices.Contains(p.Scopes, "admin") && !slices.Contains(p.Scopes, "sso:issue") {
				apperror.WriteHTTP(w, apperror.Forbidden("insufficient_scope", "api key lacks sso:issue, admin, or * scope"))
				return
			}
			scopedWS = p.WorkspaceID
			authorized = true
		}
	}
	if !authorized {
		if rawBearer, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "); ok && strings.TrimSpace(rawBearer) != "" {
			p, err := h.svc.AuthenticateOperatorBearer(r.Context(), strings.TrimSpace(rawBearer))
			if err != nil {
				apperror.WriteHTTP(w, err)
				return
			}
			if !p.Role.HasAtLeast(auth.RoleAdmin) {
				apperror.WriteHTTP(w, apperror.Forbidden("insufficient_role", "admin role required to issue sso tickets"))
				return
			}
			scopedWS = p.WorkspaceID
			authorized = true
		}
	}
	if !authorized {
		apperror.WriteHTTP(w, apperror.Unauthorized("unauthorized_sso_issuer", "valid X-SSO-Secret, scoped X-API-Key, or admin Bearer token is required"))
		return
	}

	var req struct {
		Workspace     string `json:"workspace"`
		WorkspaceSlug string `json:"workspace_slug"`
		Email         string `json:"email"`
		Name          string `json:"name"`
		Role          string `json:"role"`
		TargetPath    string `json:"target_path"`
		AutoProvision bool   `json:"auto_provision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}

	wsSlug := cmp.Or(strings.TrimSpace(req.Workspace), strings.TrimSpace(req.WorkspaceSlug))
	res, err := h.svc.IssueSSOTicket(r.Context(), auth.SSOTicketInput{
		WorkspaceSlug: wsSlug,
		WorkspaceID:   scopedWS,
		Email:         req.Email,
		Name:          req.Name,
		Role:          auth.Role(strings.TrimSpace(req.Role)),
		TargetPath:    req.TargetPath,
		AutoProvision: req.AutoProvision,
	})
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ExchangeSSOTicket exchanges a 60s single-use SSO ticket for a standard Desk JWT TokenPair.
func (h *AuthHandler) ExchangeSSOTicket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	pair, err := h.svc.ExchangeSSOTicket(r.Context(), req.Ticket)
	if err != nil {
		apperror.WriteHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pair)
}
