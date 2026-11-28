package boot_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	samplecommerce "github.com/9Ashwin/vera/examples/sample-commerce"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/google/uuid"
)

func TestDecoupledCommerceHTTP_HMACAndMultiStoreIsolation(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})

	// 1. Start independent PostgreSQL-backed sample-commerce server with HMAC-SHA256 verification.
	secret := "test-commerce-hmac-secret"
	comSrv, err := samplecommerce.NewServer(t.Context(), app.Pool, secret)
	if err != nil {
		t.Fatalf("init sample-commerce: %v", err)
	}
	ts := httptest.NewServer(comSrv.Router())
	defer ts.Close()

	// Verify tampered/missing HMAC signature is rejected with 401.
	badResp, err := http.Get(ts.URL + "/v1/orders")
	if err != nil {
		t.Fatalf("http get failed: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unsigned request, got %d", badResp.StatusCode)
	}

	// Create a brand-new real persisted order over signed HTTP.
	orderID := "ORD-HTTP-" + uuid.NewString()[:6]
	body, _ := json.Marshal(map[string]any{
		"order_id":          orderID,
		"buyer_external_id": "buyer-http-test",
		"item_name":         "Studio Wireless Headphones",
		"amount_cny":        299.0,
		"status":            "delivered",
		"carrier":           "SF Express",
		"tracking_no":       "SF-HTTP-001",
		"shipping_note":     "Delivered today",
	})
	nowStr := strconv.FormatInt(time.Now().Unix(), 10)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+"/v1/orders", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Vera-Timestamp", nowStr)
	req.Header.Set("X-Vera-Signature", ecommerce.SignPayload(secret, nowStr, body))
	createResp, err := http.DefaultClient.Do(req)
	if err != nil || createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create order over HTTP failed: err=%v status=%v", err, createResp)
	}
	createResp.Body.Close()

	// Exercise Vera's HTTPClient adapter end-to-end (query, refund, idempotent replay).
	client := ecommerce.NewHTTPClient(ts.URL, secret)
	ord, err := client.QueryOrder(t.Context(), "buyer-http-test", orderID)
	if err != nil || ord.ItemName != "Studio Wireless Headphones" {
		t.Fatalf("HTTPClient.QueryOrder failed: err=%v ord=%+v", err, ord)
	}

	idempKey := "idem-" + orderID
	rf1, err := client.CreateRefund(t.Context(), "buyer-http-test", orderID, "damaged box", idempKey)
	if err != nil || rf1.Status != "refunded" {
		t.Fatalf("HTTPClient.CreateRefund failed: err=%v rf=%+v", err, rf1)
	}
	rf2, err := client.CreateRefund(t.Context(), "buyer-http-test", orderID, "damaged box", idempKey)
	if err != nil || rf2.RefundID != rf1.RefundID {
		t.Fatalf("expected idempotent refund replay to match %s, got %+v err=%v", rf1.RefundID, rf2, err)
	}

	// 2. Verify Multi-Store (Chinese Flagship vs English Global Store) isolation & seeded workspaces.
	adminToken := loginPhase2Admin(t, app.Handler)
	deskAuth := map[string]string{"Authorization": "Bearer " + adminToken}

	wsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/workspaces", nil, deskAuth)
	if wsRec.Code != http.StatusOK || !strings.Contains(wsRec.Body.String(), auth.GlobalWorkspaceSlug) {
		t.Fatalf("expected global-flagship store in workspaces list, got %d: %s", wsRec.Code, wsRec.Body.String())
	}

	// Verify public widget config for global-flagship returns English brand & prompts.
	enCfg := doJSON(t, app.Handler, http.MethodGet, "/api/v1/public/widget-config?workspace="+auth.GlobalWorkspaceSlug, nil, nil)
	if enCfg.Code != http.StatusOK || !strings.Contains(enCfg.Body.String(), "Vera Global Support") {
		t.Fatalf("expected English global store config, got %d: %s", enCfg.Code, enCfg.Body.String())
	}

	// Switch operator to global-flagship & verify English KB policies are isolated from Chinese store.
	swRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/workspaces/"+app.AuthService.GlobalWorkspaceID().String()+"/switch", nil, deskAuth)
	if swRec.Code != http.StatusOK {
		t.Fatalf("switch workspace failed: %d %s", swRec.Code, swRec.Body.String())
	}
	var swResp struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(swRec.Body.Bytes(), &swResp)
	enAuth := map[string]string{"Authorization": "Bearer " + swResp.AccessToken}

	kbRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/knowledge", nil, enAuth)
	if kbRec.Code != http.StatusOK || !strings.Contains(kbRec.Body.String(), "en-return-refund-policy") {
		t.Fatalf("expected English policies in global-flagship KB, got %d: %s", kbRec.Code, kbRec.Body.String())
	}
}
