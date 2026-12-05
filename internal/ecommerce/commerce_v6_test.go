package ecommerce

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
)

func TestComputeRefundBreakdown_CompositeFullAndPartial(t *testing.T) {
	t.Parallel()
	svc := NewService()
	ord, err := svc.QueryOrder(context.Background(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryOrder ORD-50001: %v", err)
	}

	fullAmt, fullBD := ComputeRefundBreakdown(ord, "full", "", 0)
	if fullAmt != 598.00 || fullBD.CashRefundCNY != 498.00 || fullBD.BalanceRefundCNY != 100.00 || fullBD.CouponRestoreStatus != "unlocked" {
		t.Fatalf("unexpected full breakdown: amt=%.2f bd=%+v", fullAmt, fullBD)
	}

	partAmt, partBD := ComputeRefundBreakdown(ord, "partial", "PKG-50001-A", 1)
	if partAmt != 299.00 || partBD.CashRefundCNY != 249.00 || partBD.BalanceRefundCNY != 50.00 || partBD.CouponRestoreStatus != "forfeited" || partBD.ParcelID != "PKG-50001-A" {
		t.Fatalf("unexpected partial breakdown: amt=%.2f bd=%+v", partAmt, partBD)
	}

	// Tier classification: full composite refund (>500) -> Operator Approval; partial parcel refund (<=500) -> Visitor Confirmation.
	fullKind, _, _ := classifyApprovalTierWithMode(ord, "create_refund", "整单退货", "full", "", 0)
	if fullKind != ledger.KindApproval {
		t.Fatalf("expected Approval for full composite refund ¥598, got %s", fullKind)
	}
	partKind, _, _ := classifyApprovalTierWithMode(ord, "create_refund", "只退包裹1", "partial", "PKG-50001-A", 1)
	if partKind != ledger.KindConfirmation {
		t.Fatalf("expected Confirmation for partial parcel refund ¥299, got %s", partKind)
	}
}

func TestFulfillmentUncertainGuardrailsAndProactivePrompt(t *testing.T) {
	t.Parallel()
	svc := NewService()
	now := time.Now()

	// ORD-50002 is paid + fulfillment_uncertain -> denied for self-service write tools.
	if _, dec, denied := checkWritePreconditions(svc, "buyer-bob", "ORD-50002", "create_refund", now); !denied || dec.Action != adkruntime.ApprovalActionDeny || !strings.Contains(dec.Message, "fulfillment_uncertain") {
		t.Fatalf("expected fulfillment_uncertain deny for create_refund, got denied=%v dec=%+v", denied, dec)
	}
	if _, dec, denied := checkWritePreconditions(svc, "buyer-bob", "ORD-50002", "create_return", now); !denied || dec.Action != adkruntime.ApprovalActionDeny {
		t.Fatalf("expected fulfillment_uncertain deny for create_return, got denied=%v dec=%+v", denied, dec)
	}

	// Proactive prompt prioritizes ORD-50002 check-first instruction for buyer-bob while preserving ORD-20001 anomaly prompt.
	prompts := svc.BuildProactivePrompts("buyer-bob")
	if len(prompts.Prompts) < 4 {
		t.Fatalf("expected at least 4 prompts for buyer-bob, got %+v", prompts.Prompts)
	}
	var saw50002, saw20001 bool
	for _, p := range prompts.Prompts {
		if p.OrderID == "ORD-50002" && strings.Contains(p.Prompt, "不要重复扣款") {
			saw50002 = true
		}
		if p.OrderID == "ORD-20001" {
			saw20001 = true
		}
	}
	if !saw50002 || !saw20001 {
		t.Fatalf("expected both ORD-50002 check-first and ORD-20001 prompts, got %+v", prompts.Prompts)
	}
}

func TestInvoiceToolsLifecycleAndGates(t *testing.T) {
	t.Parallel()
	svc := NewService()
	eng := assistant.NewEngine(nil, nil)
	RegisterTools(eng, svc, nil)

	var queryInvTool assistant.Tool
	for _, tl := range eng.BaseTools() {
		if tl.Name() == "query_invoice" {
			queryInvTool = tl
		}
	}
	if queryInvTool.Name() != "query_invoice" {
		t.Fatal("expected query_invoice tool to be registered")
	}

	now := time.Now()
	// 1. Personal e-invoice within 30d -> Confirmation.
	kind, act, _, denied := checkInvoiceGate(svc, "buyer-alice", "request_invoice", map[string]any{
		"order_id":     "ORD-10086",
		"title":        "个人",
		"invoice_type": "personal_electronic",
		"email":        "alice@example.com",
	}, now)
	if denied || kind != ledger.KindConfirmation || act != adkruntime.ApprovalActionConfirm {
		t.Fatalf("expected Confirmation/Confirm for personal e-invoice, got denied=%v kind=%s act=%s", denied, kind, act)
	}

	// 2. Corporate invoice missing tax_id -> Denied.
	_, _, msg, deniedMissingTax := checkInvoiceGate(svc, "buyer-alice", "request_invoice", map[string]any{
		"order_id":     "ORD-10086",
		"title":        "上海星云科技有限公司",
		"invoice_type": "corporate_electronic",
	}, now)
	if !deniedMissingTax || !strings.Contains(msg, "tax_id") {
		t.Fatalf("expected tax_id denial, got denied=%v msg=%q", deniedMissingTax, msg)
	}

	// 3. Corporate VAT special invoice -> Operator Approval.
	kindVAT, actVAT, _, deniedVAT := checkInvoiceGate(svc, "buyer-alice", "request_invoice", map[string]any{
		"order_id":     "ORD-10086",
		"title":        "上海星云科技有限公司",
		"tax_id":       "91310115MA1K99999X",
		"invoice_type": "corporate_vat_special",
	}, now)
	if deniedVAT || kindVAT != ledger.KindApproval || actVAT != adkruntime.ApprovalActionPendingApproval {
		t.Fatalf("expected Approval/PendingApproval for VAT special invoice, got denied=%v kind=%s act=%s", deniedVAT, kindVAT, actVAT)
	}

	// 4. Issue invoice in-memory + profile reuse + duplicate request denied + red-flush succeeds.
	rec, err := svc.RequestInvoice(context.Background(), "buyer-alice", InvoiceRequestInput{
		OrderID:     "ORD-10086",
		Title:       "个人",
		InvoiceType: "personal_electronic",
		Email:       "alice@example.com",
		SaveProfile: true,
	})
	if err != nil || rec.Status != "issued" {
		t.Fatalf("RequestInvoice failed: rec=%+v err=%v", rec, err)
	}

	_, _, dupMsg, deniedDup := checkInvoiceGate(svc, "buyer-alice", "request_invoice", map[string]any{
		"order_id":     "ORD-10086",
		"title":        "上海星云科技有限公司",
		"tax_id":       "91310115MA1K99999X",
		"invoice_type": "corporate_electronic",
	}, now)
	if !deniedDup || !strings.Contains(dupMsg, "red_flush_invoice") {
		t.Fatalf("expected duplicate request_invoice denial pointing to red_flush_invoice, got denied=%v msg=%q", deniedDup, dupMsg)
	}

	kindRed, actRed, _, deniedRed := checkInvoiceGate(svc, "buyer-alice", "red_flush_invoice", map[string]any{
		"order_id":     "ORD-10086",
		"title":        "上海星云科技有限公司",
		"tax_id":       "91310115MA1K99999X",
		"invoice_type": "corporate_electronic",
		"email":        "finance@xingyun.example",
	}, now)
	if deniedRed || kindRed != ledger.KindConfirmation || actRed != adkruntime.ApprovalActionConfirm {
		t.Fatalf("expected Confirmation/Confirm for red_flush_invoice, got denied=%v kind=%s act=%s", deniedRed, kindRed, actRed)
	}

	// Execute query_invoice and verify invoice_card + saved profile payload.
	var cards []map[string]any
	ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
		BuyerExternalID: "buyer-alice",
		RecordCard:      func(c map[string]any) { cards = append(cards, c) },
	})
	res, err := queryInvTool.Execute(ctx, json.RawMessage(`{"order_id":"ORD-10086"}`))
	if err != nil {
		t.Fatalf("query_invoice execute: %v", err)
	}
	resMap, _ := res.(map[string]any)
	if hasAct, _ := resMap["has_active"].(bool); !hasAct || len(cards) != 1 || cards[0]["type"] != "invoice_card" {
		t.Fatalf("unexpected query_invoice output: res=%+v cards=%+v", res, cards)
	}
}

func TestMultiParcelLogisticsCardPayload(t *testing.T) {
	t.Parallel()
	svc := NewService()
	ord, err := svc.QueryOrder(context.Background(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryOrder ORD-50001: %v", err)
	}
	ship, err := svc.QueryShipping(context.Background(), "buyer-alice", "ORD-50001")
	if err != nil {
		t.Fatalf("QueryShipping ORD-50001: %v", err)
	}
	card := LogisticsTimelineCardPayload(ord, ship)
	parcels, ok := card["parcels"].([]OrderParcel)
	if !ok || len(parcels) != 2 {
		t.Fatalf("expected 2 parcels in logistics card, got %+v", card["parcels"])
	}
	if anom, _ := card["anomaly"].(bool); !anom {
		t.Fatalf("expected anomaly=true on delayed multi-parcel ORD-50001")
	}
}
