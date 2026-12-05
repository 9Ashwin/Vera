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

	// 6. Visitor orders endpoint exposes 6 filter tabs including invoiceable + service_hours hint.
	invTabRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/visitor/orders?tab=invoiceable", nil, map[string]string{
		"X-Visitor-Token": visToken,
	})
	if invTabRec.Code != http.StatusOK || !strings.Contains(invTabRec.Body.String(), `"invoiceable"`) || !strings.Contains(invTabRec.Body.String(), `"service_hours"`) || !strings.Contains(invTabRec.Body.String(), "ORD-50001") {
		t.Fatalf("expected invoiceable tab, ORD-50001, and service_hours hint, got %d: %s", invTabRec.Code, invTabRec.Body.String())
	}
}
