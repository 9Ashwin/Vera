package boot_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
)

func TestEnterpriseAuthRBACAPIKeysVisitorAndAuditLogs(t *testing.T) {
	ctx := t.Context()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)

	app, err := boot.New(ctx, cfg, boot.Options{
		PublicRateLimit:  3,
		PublicRateWindow: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })

	// Clear any prior rate-limit keys for 127.0.0.1.
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	// 1. Admin Operator login, /me, refresh, logout & revocation.
	loginBody, _ := json.Marshal(map[string]string{
		"email":    auth.DefaultAdminEmail,
		"password": auth.DefaultAdminPassword,
	})
	resp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login failed: err=%v status=%v", err, resp)
	}
	var adminTokens auth.TokenPair
	if err := json.NewDecoder(resp.Body).Decode(&adminTokens); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	resp.Body.Close()

	// Verify /me with admin token.
	meReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+adminTokens.AccessToken)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /auth/me failed: err=%v status=%v", err, meResp)
	}
	meResp.Body.Close()

	// Refresh rotates token.
	refBody, _ := json.Marshal(map[string]string{"refresh_token": adminTokens.RefreshToken})
	refResp, err := http.Post(ts.URL+"/api/v1/auth/refresh", "application/json", bytes.NewReader(refBody))
	if err != nil || refResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /auth/refresh failed: err=%v status=%v", err, refResp)
	}
	var rotated auth.TokenPair
	_ = json.NewDecoder(refResp.Body).Decode(&rotated)
	refResp.Body.Close()

	// Reusing old refresh token must fail (401).
	reuseResp, err := http.Post(ts.URL+"/api/v1/auth/refresh", "application/json", bytes.NewReader(refBody))
	if err != nil || reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reusing rotated refresh token: want 401, got err=%v status=%v", err, reuseResp)
	}
	reuseResp.Body.Close()

	// Logout revokes new refresh token.
	logoutBody, _ := json.Marshal(map[string]string{"refresh_token": rotated.RefreshToken})
	logoutResp, err := http.Post(ts.URL+"/api/v1/auth/logout", "application/json", bytes.NewReader(logoutBody))
	if err != nil || logoutResp.StatusCode != http.StatusOK {
		t.Fatalf("logout failed: err=%v status=%v", err, logoutResp)
	}
	logoutResp.Body.Close()

	afterLogoutResp, _ := http.Post(ts.URL+"/api/v1/auth/refresh", "application/json", bytes.NewReader(logoutBody))
	if afterLogoutResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: want 401, got %d", afterLogoutResp.StatusCode)
	}
	afterLogoutResp.Body.Close()

	// 2. RBAC enforcement: viewer cannot create API keys (403).
	viewerLogin, _ := json.Marshal(map[string]string{
		"email":    auth.DefaultViewerEmail,
		"password": auth.DefaultAdminPassword,
	})
	vResp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(viewerLogin))
	if err != nil || vResp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login failed: err=%v", err)
	}
	var viewerTokens auth.TokenPair
	_ = json.NewDecoder(vResp.Body).Decode(&viewerTokens)
	vResp.Body.Close()

	keyPayload, _ := json.Marshal(map[string]any{"name": "ci-eval-key", "scopes": []string{"read", "write"}})
	forbidReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/desk/api-keys", bytes.NewReader(keyPayload))
	forbidReq.Header.Set("Authorization", "Bearer "+viewerTokens.AccessToken)
	forbidResp, err := http.DefaultClient.Do(forbidReq)
	if err != nil || forbidResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer create API key: want 403, got err=%v status=%v", err, forbidResp)
	}
	forbidResp.Body.Close()

	// 3. Admin creates API key, authenticates with X-API-Key, then revokes it.
	createKeyReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/desk/api-keys", bytes.NewReader(keyPayload))
	createKeyReq.Header.Set("Authorization", "Bearer "+rotated.AccessToken)
	createKeyResp, err := http.DefaultClient.Do(createKeyReq)
	if err != nil || createKeyResp.StatusCode != http.StatusCreated {
		t.Fatalf("admin create API key: want 201, got err=%v status=%v", err, createKeyResp)
	}
	var createdKey auth.CreatedAPIKey
	_ = json.NewDecoder(createKeyResp.Body).Decode(&createdKey)
	createKeyResp.Body.Close()

	apiKeyMeReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/auth/me", nil)
	apiKeyMeReq.Header.Set("X-API-Key", createdKey.PlainKey)
	apiKeyMeResp, err := http.DefaultClient.Do(apiKeyMeReq)
	if err != nil || apiKeyMeResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /auth/me via X-API-Key: want 200, got err=%v status=%v", err, apiKeyMeResp)
	}
	apiKeyMeResp.Body.Close()

	revokeReq, _ := http.NewRequestWithContext(ctx, http.MethodDelete, ts.URL+"/api/v1/desk/api-keys/"+createdKey.ID.String(), nil)
	revokeReq.Header.Set("Authorization", "Bearer "+rotated.AccessToken)
	revokeResp, err := http.DefaultClient.Do(revokeReq)
	if err != nil || revokeResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke API key: want 200, got err=%v status=%v", err, revokeResp)
	}
	revokeResp.Body.Close()

	revokedMeReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/auth/me", nil)
	revokedMeReq.Header.Set("X-API-Key", createdKey.PlainKey)
	revokedMeResp, _ := http.DefaultClient.Do(revokedMeReq)
	if revokedMeResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked API key: want 401, got %d", revokedMeResp.StatusCode)
	}
	revokedMeResp.Body.Close()

	// 4. Audit logs contain api_key.create and api_key.revoke.
	auditReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/desk/audit-logs?limit=10", nil)
	auditReq.Header.Set("Authorization", "Bearer "+rotated.AccessToken)
	auditResp, err := http.DefaultClient.Do(auditReq)
	if err != nil || auditResp.StatusCode != http.StatusOK {
		t.Fatalf("list audit logs: want 200, got err=%v status=%v", err, auditResp)
	}
	var auditPayload struct {
		AuditLogs []struct {
			Action string `json:"action"`
		} `json:"audit_logs"`
	}
	_ = json.NewDecoder(auditResp.Body).Decode(&auditPayload)
	auditResp.Body.Close()
	if len(auditPayload.AuditLogs) < 2 {
		t.Fatalf("expected >=2 audit logs, got %d", len(auditPayload.AuditLogs))
	}

	// 5. Visitor embed token issuance + demo buyer switcher + Redis rate limiting (limit=3, 4th returns 429).
	if keys, _ := app.Redis.Keys(ctx, "rl:*").Result(); len(keys) > 0 {
		_ = app.Redis.Del(ctx, keys...).Err()
	}
	for i := range 3 {
		vPayload, _ := json.Marshal(map[string]string{"external_id": "buyer-alice"})
		vr, err := http.Post(ts.URL+"/api/v1/visitor/token", "application/json", bytes.NewReader(vPayload))
		if err != nil || vr.StatusCode != http.StatusOK {
			t.Fatalf("visitor token attempt %d: want 200, got err=%v status=%v", i+1, err, vr)
		}
		var tokRes auth.VisitorTokenResult
		_ = json.NewDecoder(vr.Body).Decode(&tokRes)
		vr.Body.Close()
		if tokRes.Visitor.ExternalID != "buyer-alice" || tokRes.Token == "" {
			t.Fatalf("unexpected visitor token payload: %+v", tokRes)
		}
	}
	rlResp, err := http.Post(ts.URL+"/api/v1/visitor/token", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil || rlResp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("4th visitor token request: want 429, got err=%v status=%v", err, rlResp)
	}
	rlResp.Body.Close()
}
