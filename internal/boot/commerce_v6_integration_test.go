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
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/google/uuid"
)

func signedCommerceReq(t *testing.T, secret, method, url string, body any) *http.Request {
	t.Helper()
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(bodyBytes))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Vera-Timestamp", ts)
	req.Header.Set("X-Vera-Signature", ecommerce.SignPayload(secret, ts, bodyBytes))
	return req
}

func TestCommerceV6_MultiParcelInvoicesAndAuditedCRMPII(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})
	secret := "test-v6-hmac-secret"
	comSrv, err := samplecommerce.NewServer(t.Context(), app.Pool, secret)
	if err != nil {
		t.Fatalf("init sample-commerce: %v", err)
	}
	ts := httptest.NewServer(comSrv.Router())
	defer ts.Close()

	client := ecommerce.NewHTTPClient(ts.URL, secret)

	// 1. Multi-parcel order ORD-50001 (payment breakdown, snapshot, 2 parcels & parcel events).
	ord50001, err := client.QueryOrder(t.Context(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryOrder ORD-50001: %v", err)
	}
	if ord50001.FulfillmentState != "partial_shipped" || len(ord50001.Parcels) != 2 || ord50001.PaymentBreakdown == nil || ord50001.PaymentBreakdown.CouponDiscountCNY != 50 {
		t.Fatalf("unexpected ORD-50001 hydration: %+v", ord50001)
	}
	if ord50001.ItemSnapshot == nil || ord50001.ItemSnapshot.Quantity != 2 {
		t.Fatalf("expected item snapshot on ORD-50001, got %+v", ord50001.ItemSnapshot)
	}
	ship50001, err := client.QueryShipping(t.Context(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryShipping ORD-50001: %v", err)
	}
	parcelsRaw, _ := ship50001["parcels"].([]any)
	if len(parcelsRaw) != 2 {
		t.Fatalf("expected 2 parcels from GET /shipping, got %+v", ship50001["parcels"])
	}

	// 2. Partial refund on ORD-50001 computes server-side multi-channel breakdown (no LLM math).
	partialRes, err := client.CreateRefundWithOptions(t.Context(), "buyer-alice", "ORD-50001", "退回已签收的包裹1", "idem-v6-part-"+uuid.NewString(), ecommerce.RefundOptions{
		RefundMode: "partial",
		ParcelID:   "PKG-50001-A",
		ItemCount:  1,
	})
	if err != nil {
		t.Fatalf("partial refund ORD-50001 failed: %v", err)
	}
	if partialRes.AmountCNY != 299.00 || partialRes.RefundBreakdown == nil || partialRes.RefundBreakdown.CashRefundCNY != 249.00 || partialRes.RefundBreakdown.BalanceRefundCNY != 50.00 {
		t.Fatalf("unexpected partial refund breakdown: %+v", partialRes)
	}
	// Restore ORD-50001 in commerce.orders if needed by subsequent tests? Only ORD-50001 partial refund test creates its own check at end; restore status safely? Wait — don't leave mutated shared order in shared DB if anything else reads it! Let's restore ORD-50001 status in DB cleanly right after assertion!
	_, _ = app.Pool.Exec(t.Context(), `UPDATE commerce.orders SET status = 'in_transit', refund_id = '' WHERE order_id = 'ORD-50001'`)

	// 3. ORD-50002 fulfillment_uncertain rejects refund write with 409/ErrFulfillmentUncertain.
	reqBad := signedCommerceReq(t, secret, http.MethodPost, ts.URL+"/v1/refunds", map[string]any{
		"buyer_id":        "buyer-bob",
		"order_id":        "ORD-50002",
		"reason":          "未收到",
		"idempotency_key": "idem-uncertain-" + uuid.NewString(),
	})
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatalf("post uncertain refund: %v", err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for fulfillment_uncertain refund, got %d", respBad.StatusCode)
	}

	// 4. Invoice lifecycle on ORD-10086: issue -> duplicate 409 -> red-flush void & reissue -> invoice_profiles saved.
	_, _ = app.Pool.Exec(t.Context(), `DELETE FROM commerce.invoices WHERE order_id = 'ORD-10086'`)
	_, _ = app.Pool.Exec(t.Context(), `DELETE FROM commerce.invoice_profiles WHERE buyer_external_id = 'buyer-alice'`)

	inv1, err := client.RequestInvoice(t.Context(), "buyer-alice", ecommerce.InvoiceRequestInput{
		OrderID:     "ORD-10086",
		Title:       "个人",
		InvoiceType: "personal_electronic",
		Email:       "alice@example.com",
		SaveProfile: true,
	})
	if err != nil || inv1.Status != "issued" || inv1.RedStatus != "none" {
		t.Fatalf("RequestInvoice failed: inv=%+v err=%v", inv1, err)
	}
	if _, dupErr := client.RequestInvoice(t.Context(), "buyer-alice", ecommerce.InvoiceRequestInput{
		OrderID: "ORD-10086", Title: "上海测试公司", TaxID: "91310000123456789A", InvoiceType: "corporate_electronic",
	}); dupErr == nil {
		t.Fatal("expected duplicate RequestInvoice to fail")
	}

	inv2, err := client.RedFlushInvoice(t.Context(), "buyer-alice", ecommerce.RedFlushInvoiceInput{
		OrderID:     "ORD-10086",
		Title:       "上海星云科技有限公司",
		TaxID:       "91310115MA1K88888X",
		InvoiceType: "corporate_electronic",
		Email:       "fin@xingyun.example",
		SaveProfile: true,
	})
	if err != nil || inv2.Status != "issued" || inv2.RedStatus != "red_issued" || inv2.InvoiceID == inv1.InvoiceID {
		t.Fatalf("RedFlushInvoice failed: inv2=%+v err=%v", inv2, err)
	}

	profs, err := client.ListInvoiceProfiles(t.Context(), "buyer-alice")
	if err != nil || len(profs) == 0 || profs[0].TaxID != "91310115MA1K88888X" {
		t.Fatalf("ListInvoiceProfiles mismatch: profs=%+v err=%v", profs, err)
	}

	// 5. Operator Desk CRM PII masking & audited reveal (never store plaintext PII in audit_logs).
	adminToken := loginPhase2Admin(t, app.Handler)
	visToken := issuePhase2Visitor(t, app.Handler, "buyer-alice", "Alice")
	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if convRec.Code != http.StatusCreated {
		t.Fatalf("create conversation failed: %d %s", convRec.Code, convRec.Body.String())
	}
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &conv)

	crmRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+conv.ID+"/crm", nil, map[string]string{
		"Authorization": "Bearer " + adminToken,
	})
	if crmRec.Code != http.StatusOK {
		t.Fatalf("GET crm failed: %d %s", crmRec.Code, crmRec.Body.String())
	}
	crmBody := crmRec.Body.String()
	if strings.Contains(crmBody, "13812345678") || strings.Contains(crmBody, "张江高科园区 88 号") || strings.Contains(crmBody, "1204 室") {
		t.Fatalf("CRM leaked plaintext PII by default: %s", crmBody)
	}
	if !strings.Contains(crmBody, "138****5678") || !strings.Contains(crmBody, "上海市浦东新区****") {
		t.Fatalf("expected masked phone & address in CRM response, got: %s", crmBody)
	}

	// Reveal phone + shipping_address and assert audit log contains non-plaintext audit record.
	revPhone := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/crm/reveal", map[string]any{
		"field":  "phone",
		"reason": "回访物流异常处理",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if revPhone.Code != http.StatusOK || !strings.Contains(revPhone.Body.String(), "13812345678") {
		t.Fatalf("reveal phone failed: %d %s", revPhone.Code, revPhone.Body.String())
	}

	revAddr := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+conv.ID+"/crm/reveal", map[string]any{
		"field":    "shipping_address",
		"order_id": "ORD-10086",
		"reason":   "核对改址请求",
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if revAddr.Code != http.StatusOK || !strings.Contains(revAddr.Body.String(), "张江高科园区 88 号") {
		t.Fatalf("reveal shipping_address failed: %d %s", revAddr.Code, revAddr.Body.String())
	}

	logs, err := app.AuthService.ListAuditLogs(t.Context(), app.AuthService.DefaultWorkspaceID(), 20)
	if err != nil {
		t.Fatalf("ListAuditLogs: %v", err)
	}
	var revealAuditCount int
	for _, lg := range logs {
		if lg.Action == "crm.pii_revealed" && lg.ResourceID == conv.ID {
			revealAuditCount++
			pay := string(lg.Payload)
			if strings.Contains(pay, "13812345678") || strings.Contains(pay, "张江高科园区 88 号") {
				t.Fatalf("audit_logs leaked plaintext PII in payload: %s", pay)
			}
		}
	}
	if revealAuditCount < 2 {
		t.Fatalf("expected 2 crm.pii_revealed audit records for conv %s, got %d", conv.ID, revealAuditCount)
	}

	// 6. Visitor & Storefront orders endpoints expose 6 filter tabs including invoiceable + service_hours hint.
	invTabRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/orders?tab=invoiceable", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if invTabRec.Code != http.StatusOK || !strings.Contains(invTabRec.Body.String(), `"invoiceable"`) || !strings.Contains(invTabRec.Body.String(), `"service_hours"`) || !strings.Contains(invTabRec.Body.String(), "ORD-50001") {
		t.Fatalf("expected invoiceable tab, ORD-50001, and service_hours hint, got %d: %s", invTabRec.Code, invTabRec.Body.String())
	}
	sfTabRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/storefront/orders?tab=invoiceable", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if sfTabRec.Code != http.StatusOK || !strings.Contains(sfTabRec.Body.String(), `"invoiceable"`) || !strings.Contains(sfTabRec.Body.String(), `"service_hours"`) || !strings.Contains(sfTabRec.Body.String(), "ORD-50001") {
		t.Fatalf("expected storefront invoiceable tab, ORD-50001, and service_hours hint, got %d: %s", sfTabRec.Code, sfTabRec.Body.String())
	}
}

func TestCommerceV6_LegacyPre006SchemaUpgrade(t *testing.T) {
	app := bootPhase2App(t, boot.Options{})
	if _, err := app.Pool.Exec(t.Context(), `DROP SCHEMA IF EXISTS commerce CASCADE`); err != nil {
		t.Fatalf("drop commerce schema: %v", err)
	}

	pre006DDL := `
CREATE SCHEMA commerce;

CREATE TABLE commerce.orders (
    order_id TEXT PRIMARY KEY,
    buyer_external_id TEXT NOT NULL,
    sku TEXT NOT NULL DEFAULT '',
    item_name TEXT NOT NULL,
    amount_cny DOUBLE PRECISION NOT NULL,
    status TEXT NOT NULL DEFAULT 'delivered',
    delivered_at TIMESTAMPTZ,
    carrier TEXT NOT NULL DEFAULT '顺丰速运',
    tracking_no TEXT NOT NULL DEFAULT '',
    shipping_address TEXT NOT NULL DEFAULT '',
    shipping_note TEXT NOT NULL DEFAULT '',
    refund_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce.shipment_events (
    id BIGSERIAL PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    location TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    detail TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_commerce_shipment_events_order
    ON commerce.shipment_events(order_id, occurred_at DESC);

CREATE TABLE commerce.refunds (
    refund_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    amount_cny DOUBLE PRECISION NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT UNIQUE,
    status TEXT NOT NULL DEFAULT 'refunded',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce.returns (
    return_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    return_address TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'return_requested',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce.inventory (
    sku TEXT PRIMARY KEY,
    item_name TEXT NOT NULL,
    price_cny DOUBLE PRECISION NOT NULL,
    available INT NOT NULL DEFAULT 0,
    warehouse TEXT NOT NULL DEFAULT '华东主仓',
    subtitle TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'audio',
    image_url TEXT NOT NULL DEFAULT '',
    specs_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    warranty_policy TEXT NOT NULL DEFAULT '7天无理由退货 · 1年官方质保',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce.customers (
    customer_id TEXT PRIMARY KEY,
    handle TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    phone TEXT NOT NULL DEFAULT '',
    default_address TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE commerce.invoices (
    invoice_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL UNIQUE REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    title TEXT NOT NULL,
    tax_id TEXT NOT NULL DEFAULT '',
    invoice_type TEXT NOT NULL DEFAULT 'personal_electronic',
    amount_cny DOUBLE PRECISION NOT NULL,
    status TEXT NOT NULL DEFAULT 'issued',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
`
	if _, err := app.Pool.Exec(t.Context(), pre006DDL); err != nil {
		t.Fatalf("create pre-006 schema: %v", err)
	}

	if _, err := app.Pool.Exec(t.Context(), `
		INSERT INTO commerce.orders (
			order_id, buyer_external_id, sku, item_name, amount_cny,
			status, delivered_at, carrier, tracking_no, shipping_address, shipping_note
		) VALUES (
			'ORD-10086', 'buyer-alice', 'SKU-ANC-PRO', '无线降噪耳机 Pro', 199.00,
			'delivered', now() - interval '72 hours', '顺丰速运', 'SF100860001',
			'上海市浦东新区张江高科园区 88 号 3 栋 1204 室', '已由本人签收（3天前）'
		);
		INSERT INTO commerce.shipment_events (order_id, location, status, detail, occurred_at)
		VALUES ('ORD-10086', '上海市浦东新区', 'delivered', '已由本人签收', now() - interval '72 hours');
		INSERT INTO commerce.invoices (invoice_id, order_id, buyer_external_id, title, invoice_type, amount_cny, status)
		VALUES ('INV-LEGACY-1', 'ORD-10086', 'buyer-alice', '个人', 'personal_electronic', 199.00, 'issued');
	`); err != nil {
		t.Fatalf("seed legacy pre-006 rows: %v", err)
	}

	secret := "test-legacy-upgrade-secret"
	if _, err := samplecommerce.NewServer(t.Context(), app.Pool, secret); err != nil {
		t.Fatalf("first upgrade InitSchemaAndSeed failed: %v", err)
	}
	comSrv, err := samplecommerce.NewServer(t.Context(), app.Pool, secret)
	if err != nil {
		t.Fatalf("second idempotent InitSchemaAndSeed failed: %v", err)
	}
	ts := httptest.NewServer(comSrv.Router())
	defer ts.Close()

	client := ecommerce.NewHTTPClient(ts.URL, secret)

	// Verify existing ORD-10086 received 006 backfill (ItemSnapshot + PaymentBreakdown).
	ord10086, err := client.QueryOrder(t.Context(), "buyer-alice", "ORD-10086")
	if err != nil {
		t.Fatalf("QueryOrder ORD-10086: %v", err)
	}
	if ord10086.ItemSnapshot == nil || ord10086.ItemSnapshot.SKU != "SKU-ANC-PRO" {
		t.Fatalf("expected backfilled ItemSnapshot SKU-ANC-PRO on ORD-10086, got %+v", ord10086.ItemSnapshot)
	}
	if ord10086.PaymentBreakdown == nil || ord10086.PaymentBreakdown.CashPaidCNY != 199.00 {
		t.Fatalf("expected backfilled PaymentBreakdown CashPaidCNY=199 on ORD-10086, got %+v", ord10086.PaymentBreakdown)
	}

	// Verify multi-parcel ORD-50001 and parcel-scoped shipment events were seeded cleanly.
	ord50001, err := client.QueryOrder(t.Context(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryOrder ORD-50001: %v", err)
	}
	if len(ord50001.Parcels) != 2 {
		t.Fatalf("expected 2 parcels on ORD-50001 after upgrade, got %+v", ord50001.Parcels)
	}
	ship50001, err := client.QueryShipping(t.Context(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryShipping ORD-50001: %v", err)
	}
	eventsRaw, _ := ship50001["events"].([]any)
	var taggedEvents int
	for _, item := range eventsRaw {
		ev, _ := item.(map[string]any)
		if pid, _ := ev["parcel_id"].(string); pid != "" {
			taggedEvents++
		}
	}
	if taggedEvents == 0 {
		t.Fatalf("expected parcel_id-tagged shipment events for ORD-50001, got %+v", ship50001["events"])
	}

	// Verify legacy invoices_order_id_key constraint was dropped and partial unique index allows red-flush reissue.
	reissued, err := client.RedFlushInvoice(t.Context(), "buyer-alice", ecommerce.RedFlushInvoiceInput{
		OrderID:     "ORD-10086",
		Title:       "上海旧库升级科技有限公司",
		TaxID:       "91310115MA1K99999X",
		InvoiceType: "corporate_electronic",
		Email:       "billing@legacy-upgrade.example",
	})
	if err != nil {
		t.Fatalf("RedFlushInvoice on legacy invoice failed: %v", err)
	}
	if reissued.Status != "issued" || reissued.RedStatus != "red_issued" || reissued.InvoiceID == "INV-LEGACY-1" {
		t.Fatalf("unexpected reissued invoice after red-flush: %+v", reissued)
	}

	// Reset ORD-10086 invoice state so shared test DB stays clean for downstream tests.
	_, _ = app.Pool.Exec(t.Context(), `DELETE FROM commerce.invoices WHERE order_id = 'ORD-10086'`)
}
