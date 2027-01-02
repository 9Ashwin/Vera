package boot_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/google/uuid"
)

func TestADKSurface_CrossTenantIsolationAndRoleGuard(t *testing.T) {
	app := bootTestApp(t, boot.Options{})
	adminTokA := loginTestAdmin(t, app.Handler)

	// 1. Non-admin operator ("operator") must be rejected with 403 on /api/v1/adk/*.
	opPair, err := app.AuthService.LoginOperator(t.Context(), "default", auth.DefaultOperatorEmail, auth.DefaultAdminPassword)
	if err != nil {
		t.Fatalf("LoginOperator default operator: %v", err)
	}
	reqOp := httptest.NewRequest(http.MethodGet, "/api/v1/adk/list-apps", nil)
	reqOp.Header.Set("Authorization", "Bearer "+opPair.AccessToken)
	recOp := httptest.NewRecorder()
	app.Handler.ServeHTTP(recOp, reqOp)
	if recOp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for role=operator on /api/v1/adk/list-apps, got %d %s", recOp.Code, recOp.Body.String())
	}

	// 2. Owner/Admin in default workspace creates an ADK session under user "shared-user".
	sessID := "tenant-iso-" + uuid.NewString()[:8]
	createBody, _ := json.Marshal(map[string]any{"state": map[string]any{"owner_ws": "default"}})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/adk/apps/vera/users/shared-user/sessions/"+sessID, bytes.NewReader(createBody))
	reqCreate.Header.Set("Authorization", "Bearer "+adminTokA)
	reqCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	app.Handler.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusOK && recCreate.Code != http.StatusCreated {
		t.Fatalf("default workspace create ADK session failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	t.Cleanup(func() {
		delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/adk/apps/vera/users/shared-user/sessions/"+sessID, nil)
		delReq.Header.Set("Authorization", "Bearer "+adminTokA)
		app.Handler.ServeHTTP(httptest.NewRecorder(), delReq)
	})

	// 3. Admin logged into global-flagship workspace must NOT see default workspace's session.
	globalPair, err := app.AuthService.LoginOperator(t.Context(), auth.GlobalWorkspaceSlug, auth.DefaultAdminEmail, auth.DefaultAdminPassword)
	if err != nil {
		t.Fatalf("LoginOperator global-flagship admin: %v", err)
	}
	reqGetB := httptest.NewRequest(http.MethodGet, "/api/v1/adk/apps/vera/users/shared-user/sessions/"+sessID, nil)
	reqGetB.Header.Set("Authorization", "Bearer "+globalPair.AccessToken)
	recGetB := httptest.NewRecorder()
	app.Handler.ServeHTTP(recGetB, reqGetB)
	if recGetB.Code == http.StatusOK {
		t.Fatalf("tenant leak: global-flagship admin read default workspace session: %s", recGetB.Body.String())
	}

	// 4. Explicit cross-tenant prefixed user_id from global-flagship must be rejected.
	wsA := app.AuthService.DefaultWorkspaceID()
	reqCross := httptest.NewRequest(http.MethodGet, "/api/v1/adk/apps/vera/users/"+wsA.String()+":shared-user/sessions/"+sessID, nil)
	reqCross.Header.Set("Authorization", "Bearer "+globalPair.AccessToken)
	recCross := httptest.NewRecorder()
	app.Handler.ServeHTTP(recCross, reqCross)
	if recCross.Code == http.StatusOK {
		t.Fatalf("cross-tenant user_id bypass: %s", recCross.Body.String())
	}

	// 5. Default workspace admin can read its own session.
	reqGetA := httptest.NewRequest(http.MethodGet, "/api/v1/adk/apps/vera/users/shared-user/sessions/"+sessID, nil)
	reqGetA.Header.Set("Authorization", "Bearer "+adminTokA)
	recGetA := httptest.NewRecorder()
	app.Handler.ServeHTTP(recGetA, reqGetA)
	if recGetA.Code != http.StatusOK {
		t.Fatalf("default workspace admin expected 200 on own session, got %d %s", recGetA.Code, recGetA.Body.String())
	}
}
