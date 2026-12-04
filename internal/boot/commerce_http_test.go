package boot_test

import (
	"bytes"
	"context"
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
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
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

func TestStorefrontBFF_AuthCheckoutLifecycleAndIsolation(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	requireInfra(t, cfg)

	pool, err := pgxpool.New(t.Context(), cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	secret := "test-storefront-hmac-secret"
	comSrv, err := samplecommerce.NewServer(t.Context(), pool, secret)
	if err != nil {
		t.Fatalf("init sample-commerce: %v", err)
	}
	comTS := httptest.NewServer(comSrv.Router())
	defer comTS.Close()

	cfg.CommerceAPIURL = comTS.URL
	cfg.CommerceHMACSecret = secret
	cfg.WeComKFURL = "https://work.weixin.qq.com/kfid/kf_test"

	app, err := boot.New(t.Context(), cfg, boot.Options{})
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	suffix := strings.ToLower(strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
	aliceHandle := "alice_" + suffix
	bobHandle := "bob_" + suffix
	createdOrderID := ""

	t.Cleanup(func() {
		bg := context.Background()
		if createdOrderID != "" {
			_, _ = pool.Exec(bg, "DELETE FROM commerce.orders WHERE order_id = $1", createdOrderID)
			_, _ = pool.Exec(bg, "UPDATE commerce.inventory SET available = available + 1 WHERE sku = 'SKU-COFFEE-MINI'")
		}
		_, _ = pool.Exec(bg, "DELETE FROM commerce.customers WHERE handle = ANY($1)", []string{aliceHandle, bobHandle})
	})

	// 1. Public catalog + WeCom KF link
	catRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/storefront/catalog", nil, nil)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), "SKU-ANC-PRO") || !strings.Contains(catRec.Body.String(), "kf_test") {
		t.Fatalf("catalog failed: %d %s", catRec.Code, catRec.Body.String())
	}

	// 2. Guest token issuance enforces guest- prefix & blocks order/checkout endpoints
	guestRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/guest", map[string]string{
		"guest_id": "user-alice", // spoof attempt must be ignored
	}, nil)
	if guestRec.Code != http.StatusOK {
		t.Fatalf("guest auth failed: %d %s", guestRec.Code, guestRec.Body.String())
	}
	var guestResp struct {
		Mode    string `json:"mode"`
		Token   string `json:"token"`
		Visitor struct {
			ExternalID string `json:"external_id"`
		} `json:"visitor"`
	}
	_ = json.Unmarshal(guestRec.Body.Bytes(), &guestResp)
	if guestResp.Mode != "guest" || !strings.HasPrefix(guestResp.Visitor.ExternalID, "guest-") {
		t.Fatalf("guest external_id must start with guest-, got %+v", guestResp)
	}
	guestHeader := map[string]string{"X-Visitor-Token": guestResp.Token}
	if rec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/storefront/orders", nil, guestHeader); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected guest orders access to return 401, got %d", rec.Code)
	}
	if rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders", map[string]any{
		"sku": "SKU-COFFEE-MINI", "quantity": 1, "shipping_address": "上海市",
	}, guestHeader); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected guest checkout to return 401, got %d", rec.Code)
	}
	if rec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/storefront/profile/address", map[string]string{
		"default_address": "北京市朝阳区 1 号",
	}, guestHeader); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected guest address patch to return 401, got %d", rec.Code)
	}

	// 3. Real customer register, duplicate reject (409), wrong password (401), login (200)
	regAlice := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/register", map[string]string{
		"handle": aliceHandle, "display_name": "Alice Test", "password": "secret123", "default_address": "上海市浦东新区 88 号",
	}, nil)
	if regAlice.Code != http.StatusCreated {
		t.Fatalf("register alice failed: %d %s", regAlice.Code, regAlice.Body.String())
	}
	if dup := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/register", map[string]string{
		"handle": aliceHandle, "password": "secret123",
	}, nil); dup.Code != http.StatusConflict {
		t.Fatalf("expected duplicate register 409, got %d", dup.Code)
	}
	if badLogin := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/login", map[string]string{
		"handle": aliceHandle, "password": "wrongpassword",
	}, nil); badLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected bad password 401, got %d", badLogin.Code)
	}
	loginAlice := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/login", map[string]string{
		"handle": aliceHandle, "password": "secret123",
	}, nil)
	if loginAlice.Code != http.StatusOK {
		t.Fatalf("login alice failed: %d %s", loginAlice.Code, loginAlice.Body.String())
	}
	var aliceAuth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginAlice.Body.Bytes(), &aliceAuth)
	aliceHeader := map[string]string{"X-Visitor-Token": aliceAuth.Token}

	if badAddr := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/storefront/profile/address", map[string]string{
		"default_address": "   ",
	}, aliceHeader); badAddr.Code != http.StatusBadRequest {
		t.Fatalf("expected empty default_address patch to return 400, got %d %s", badAddr.Code, badAddr.Body.String())
	}
	const updatedAddr = "杭州市西湖区文三路 90 号"
	patchAddr := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/storefront/profile/address", map[string]string{
		"default_address": updatedAddr,
	}, aliceHeader)
	if patchAddr.Code != http.StatusOK || !strings.Contains(patchAddr.Body.String(), updatedAddr) {
		t.Fatalf("patch default_address failed: %d %s", patchAddr.Code, patchAddr.Body.String())
	}
	reLoginAlice := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/login", map[string]string{
		"handle": aliceHandle, "password": "secret123",
	}, nil)
	if reLoginAlice.Code != http.StatusOK || !strings.Contains(reLoginAlice.Body.String(), updatedAddr) {
		t.Fatalf("updated address did not persist on re-login: %d %s", reLoginAlice.Code, reLoginAlice.Body.String())
	}

	regBob := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/auth/register", map[string]string{
		"handle": bobHandle, "display_name": "Bob Test", "password": "secret123",
	}, nil)
	if regBob.Code != http.StatusCreated {
		t.Fatalf("register bob failed: %d %s", regBob.Code, regBob.Body.String())
	}
	var bobAuth struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(regBob.Body.Bytes(), &bobAuth)
	bobHeader := map[string]string{"X-Visitor-Token": bobAuth.Token}

	// 4. Atomic checkout & stock decrement & over-stock rejection
	coRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders", map[string]any{
		"sku": "SKU-COFFEE-MINI", "quantity": 1, "shipping_address": "上海市浦东新区 88 号",
	}, aliceHeader)
	if coRec.Code != http.StatusCreated {
		t.Fatalf("checkout failed: %d %s", coRec.Code, coRec.Body.String())
	}
	var createdOrd ecommerce.Order
	_ = json.Unmarshal(coRec.Body.Bytes(), &createdOrd)
	createdOrderID = createdOrd.OrderID
	if createdOrd.Status != "pending_shipment" {
		t.Fatalf("expected pending_shipment, got %+v", createdOrd)
	}

	if oosRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders", map[string]any{
		"sku": "SKU-AROMA-BOX6", "quantity": 10, "shipping_address": "上海市浦东新区 88 号",
	}, aliceHeader); oosRec.Code != http.StatusConflict {
		t.Fatalf("expected out of stock 409, got %d %s", oosRec.Code, oosRec.Body.String())
	}

	// 5. Cross-buyer isolation (Bob cannot inspect or advance Alice's order)
	if rec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/storefront/orders/"+createdOrderID+"/shipping", nil, bobHeader); rec.Code != http.StatusForbidden {
		t.Fatalf("expected Bob shipping query 403, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders/"+createdOrderID+"/advance", nil, bobHeader); rec.Code != http.StatusForbidden {
		t.Fatalf("expected Bob advance 403, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Lifecycle transitions: pending_shipment -> in_transit -> delivered -> refund works
	adv1 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders/"+createdOrderID+"/advance", nil, aliceHeader)
	if adv1.Code != http.StatusOK || !strings.Contains(adv1.Body.String(), `"in_transit"`) {
		t.Fatalf("advance 1 failed: %d %s", adv1.Code, adv1.Body.String())
	}
	adv2 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/storefront/orders/"+createdOrderID+"/advance", nil, aliceHeader)
	if adv2.Code != http.StatusOK || !strings.Contains(adv2.Body.String(), `"delivered"`) {
		t.Fatalf("advance 2 failed: %d %s", adv2.Code, adv2.Body.String())
	}
	shipRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/storefront/orders/"+createdOrderID+"/shipping", nil, aliceHeader)
	if shipRec.Code != http.StatusOK || !strings.Contains(shipRec.Body.String(), `"events"`) {
		t.Fatalf("alice shipping failed: %d %s", shipRec.Code, shipRec.Body.String())
	}

	rf, err := app.CommerceProvider.CreateRefund(t.Context(), "user-"+aliceHandle, createdOrderID, "七天无理由测试", "idem-sf-"+createdOrderID)
	if err != nil || rf.Status != "refunded" {
		t.Fatalf("refund on delivered checkout order failed: %+v err=%v", rf, err)
	}
}
