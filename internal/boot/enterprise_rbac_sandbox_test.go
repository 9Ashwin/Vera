package boot_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/google/uuid"
)

func TestEnterpriseRBACMembersInvitationsAndSandboxGuard(t *testing.T) {
	ctx := t.Context()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)

	cfg.EnableDemoQuickLogin = false
	cfg.SandboxEnabled = true
	cfg.SandboxInviteCode = "friend-pass-2026"
	cfg.SandboxTTLHours = 1
	cfg.SandboxMaxActive = 50
	cfg.SandboxRateLimitHour = 10
	cfg.SandboxRateLimitDay = 20

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	// Clear sandbox rate limit keys for 127.0.0.1.
	if keys, _ := app.Redis.Keys(ctx, "rl:sandbox_*").Result(); len(keys) > 0 {
		_ = app.Redis.Del(ctx, keys...).Err()
	}

	// 1. Public auth config reflects hardened defaults (no quick demo login, sandbox requires invite code).
	cfgRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/auth/config", nil, nil)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("GET /auth/config: got %d %s", cfgRec.Code, cfgRec.Body.String())
	}
	var authCfg struct {
		DemoQuickLogin      bool `json:"demo_quick_login"`
		SandboxEnabled      bool `json:"sandbox_enabled"`
		SandboxRequiresCode bool `json:"sandbox_requires_code"`
	}
	_ = json.Unmarshal(cfgRec.Body.Bytes(), &authCfg)
	if authCfg.DemoQuickLogin || !authCfg.SandboxEnabled || !authCfg.SandboxRequiresCode {
		t.Fatalf("unexpected auth config: %+v", authCfg)
	}

	// 2. Sandbox rejects missing/wrong invite code with 403, accepts valid invite code with 201.
	badSb := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/sandbox", map[string]any{
		"locale":      "zh",
		"invite_code": "wrong-code",
	}, nil)
	if badSb.Code != http.StatusForbidden {
		t.Fatalf("sandbox with wrong invite code: got %d, want 403", badSb.Code)
	}

	okSb := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/sandbox", map[string]any{
		"locale":      "en",
		"invite_code": "friend-pass-2026",
	}, nil)
	if okSb.Code != http.StatusCreated {
		t.Fatalf("sandbox with valid invite code: got %d %s", okSb.Code, okSb.Body.String())
	}
	var sbResp struct {
		WorkspaceSlug string `json:"workspace_slug"`
	}
	_ = json.Unmarshal(okSb.Body.Bytes(), &sbResp)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM workspaces WHERE slug = $1`, sbResp.WorkspaceSlug)
	})

	// 3. Owner logs in and provisions an Admin colleague directly with generated password.
	ownerToken := loginPhase2Admin(t, app.Handler)
	ownerHdr := map[string]string{"Authorization": "Bearer " + ownerToken}

	tag := uuid.NewString()[:8]
	adminEmail := "admin-" + tag + "@corp.local"
	createAdminRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/members", map[string]any{
		"email": adminEmail,
		"name":  "Team Admin " + tag,
		"role":  "admin",
	}, ownerHdr)
	if createAdminRec.Code != http.StatusCreated {
		t.Fatalf("owner create admin member: got %d %s", createAdminRec.Code, createAdminRec.Body.String())
	}
	var createdAdmin auth.CreatedMemberResult
	_ = json.Unmarshal(createAdminRec.Body.Bytes(), &createdAdmin)
	if createdAdmin.InitialPassword == "" || !createdAdmin.Member.MustChangePassword {
		t.Fatalf("expected generated initial password and must_change_password=true, got %+v", createdAdmin)
	}
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM operators WHERE id = $1`, createdAdmin.Member.ID)
	})

	// 4. Colleague logs in with initial password (no workspace slug needed), then changes own password.
	colLoginRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    adminEmail,
		"password": createdAdmin.InitialPassword,
	}, nil)
	if colLoginRec.Code != http.StatusOK {
		t.Fatalf("colleague login failed: %d %s", colLoginRec.Code, colLoginRec.Body.String())
	}
	var colTokens auth.TokenPair
	_ = json.Unmarshal(colLoginRec.Body.Bytes(), &colTokens)
	oldColHdr := map[string]string{"Authorization": "Bearer " + colTokens.AccessToken}

	changePwRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/profile/password", map[string]string{
		"current_password": createdAdmin.InitialPassword,
		"new_password":     "NewStrongPass!2026",
	}, oldColHdr)
	if changePwRec.Code != http.StatusOK {
		t.Fatalf("change own password failed: %d %s", changePwRec.Code, changePwRec.Body.String())
	}
	var rotatedCol auth.TokenPair
	_ = json.Unmarshal(changePwRec.Body.Bytes(), &rotatedCol)
	if rotatedCol.Operator.MustChangePassword {
		t.Fatalf("expected must_change_password=false after password rotation")
	}

	// Old JWT must be immediately rejected via token_version increment.
	staleRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/auth/me", nil, oldColHdr)
	if staleRec.Code != http.StatusUnauthorized {
		t.Fatalf("stale token after password change: got %d, want 401", staleRec.Code)
	}

	// 5. Privilege hierarchy: Admin cannot assign Owner or call Owner-only API Keys, but CAN create invite links for Operator.
	adminHdr := map[string]string{"Authorization": "Bearer " + rotatedCol.AccessToken}

	forbidOwnerAssign := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/members", map[string]any{
		"email": "hijack-" + tag + "@corp.local",
		"name":  "Illegal Owner",
		"role":  "owner",
	}, adminHdr)
	if forbidOwnerAssign.Code != http.StatusForbidden {
		t.Fatalf("admin assigning owner: got %d, want 403", forbidOwnerAssign.Code)
	}

	forbidAPIKey := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/api-keys", nil, adminHdr)
	if forbidAPIKey.Code != http.StatusForbidden {
		t.Fatalf("admin accessing owner-only api keys: got %d, want 403", forbidAPIKey.Code)
	}

	invRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/invitations", map[string]any{
		"role":             "operator",
		"note":             "New support shift",
		"max_uses":         1,
		"expires_in_hours": 24,
	}, adminHdr)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("admin create operator invite: got %d %s", invRec.Code, invRec.Body.String())
	}
	var createdInv auth.CreatedInvitationResult
	_ = json.Unmarshal(invRec.Body.Bytes(), &createdInv)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM workspace_invitations WHERE id = $1`, createdInv.Invitation.ID)
	})

	// 6. Invite preview & redemption (single-use enforced).
	prevRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/auth/invitations/"+createdInv.Token, nil, nil)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview invitation: got %d %s", prevRec.Code, prevRec.Body.String())
	}

	opEmail := "op-" + tag + "@corp.local"
	acceptRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/invitations/"+createdInv.Token+"/accept", map[string]string{
		"email":    opEmail,
		"name":     "Invited Agent",
		"password": "AgentPassword!2026",
	}, nil)
	if acceptRec.Code != http.StatusCreated {
		t.Fatalf("accept invitation: got %d %s", acceptRec.Code, acceptRec.Body.String())
	}
	var opTokens auth.TokenPair
	_ = json.Unmarshal(acceptRec.Body.Bytes(), &opTokens)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM operators WHERE id = $1`, opTokens.Operator.SubjectID)
	})

	// Second use of single-use invite must fail.
	secondAccept := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/invitations/"+createdInv.Token+"/accept", map[string]string{
		"email":    "op2-" + tag + "@corp.local",
		"name":     "Second Agent",
		"password": "AgentPassword!2026",
	}, nil)
	if secondAccept.Code != http.StatusBadRequest {
		t.Fatalf("exhausted invite reuse: got %d, want 400", secondAccept.Code)
	}

	// 7. Disabling colleague immediately revokes their active access JWT.
	disableRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/members/"+opTokens.Operator.SubjectID.String()+"/status", map[string]bool{
		"is_active": false,
	}, adminHdr)
	if disableRec.Code != http.StatusOK {
		t.Fatalf("disable operator: got %d %s", disableRec.Code, disableRec.Body.String())
	}

	opMeAfterDisable := doJSON(t, app.Handler, http.MethodGet, "/api/v1/auth/me", nil, map[string]string{
		"Authorization": "Bearer " + opTokens.AccessToken,
	})
	if opMeAfterDisable.Code != http.StatusUnauthorized {
		t.Fatalf("disabled operator active JWT: got %d, want 401", opMeAfterDisable.Code)
	}
}
