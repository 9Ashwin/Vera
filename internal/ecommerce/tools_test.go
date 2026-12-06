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

func TestListBuyerOrdersIsolationAndWindow(t *testing.T) {
	svc := NewService()
	eng := assistant.NewEngine(nil, nil)
	RegisterTools(eng, svc, nil)

	var listTool assistant.Tool
	found := false
	for _, tl := range eng.BaseTools() {
		if tl.Name() == "list_buyer_orders" {
			listTool = tl
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected list_buyer_orders tool to be registered")
	}

	ctxAlice := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
		BuyerExternalID: "buyer-alice",
	})
	rawAlice, err := listTool.Execute(ctxAlice, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("list_buyer_orders alice: %v", err)
	}
	mAlice, _ := rawAlice.(map[string]any)
	ordersAlice, _ := mAlice["orders"].([]map[string]any)
	if len(ordersAlice) != 4 {
		t.Fatalf("expected 4 orders for buyer-alice, got %d (%+v)", len(ordersAlice), ordersAlice)
	}
	for _, o := range ordersAlice {
		if o["order_id"] == "ORD-20001" || o["order_id"] == "ORD-40001" || o["order_id"] == "ORD-50002" {
			t.Fatalf("buyer-alice leaked foreign order: %+v", o)
		}
	}

	ctxBob := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
		BuyerExternalID: "buyer-bob",
	})
	rawBob, err := listTool.Execute(ctxBob, json.RawMessage(`{"tab":"in_transit"}`))
	if err != nil {
		t.Fatalf("list_buyer_orders bob: %v", err)
	}
	mBob, _ := rawBob.(map[string]any)
	ordersBob, _ := mBob["orders"].([]map[string]any)
	if len(ordersBob) != 1 || ordersBob[0]["order_id"] != "ORD-20001" {
		t.Fatalf("expected only ORD-20001 for buyer-bob, got %+v", ordersBob)
	}
}

func TestWritePreconditionsAndApprovalTier(t *testing.T) {
	svc := NewService()
	now := time.Now()

	// 1. Cross-buyer IDOR attempt is denied cleanly.
	if _, dec, deny := checkWritePreconditions(svc, "buyer-bob", "ORD-10086", "create_refund", now); !deny || dec.Action != adkruntime.ApprovalActionDeny {
		t.Fatalf("expected cross-buyer deny, got deny=%v dec=%+v", deny, dec)
	}

	// 2. In-transit order (ORD-20001) is deterministically denied for create_refund.
	if _, dec, deny := checkWritePreconditions(svc, "buyer-bob", "ORD-20001", "create_refund", now); !deny || dec.Action != adkruntime.ApprovalActionDeny || !strings.Contains(dec.Message, "in_transit") {
		t.Fatalf("expected in-transit deny, got deny=%v dec=%+v", deny, dec)
	}

	// 3. Expired >7d order (ORD-30001, buyer-alice) is deterministically denied.
	if _, dec, deny := checkWritePreconditions(svc, "buyer-alice", "ORD-30001", "create_return", now); !deny || dec.Action != adkruntime.ApprovalActionDeny || !strings.Contains(dec.Message, "7-day") {
		t.Fatalf("expected 7-day expiry deny, got deny=%v dec=%+v", deny, dec)
	}

	// 4. Already refunded order is denied.
	svc.mu.Lock()
	svc.orders["ORD-10086"].Status = "refunded"
	svc.orders["ORD-10086"].RefundID = "RF-DONE-1"
	svc.mu.Unlock()
	if _, dec, deny := checkWritePreconditions(svc, "buyer-alice", "ORD-10086", "create_refund", now); !deny || !strings.Contains(dec.Message, "RF-DONE-1") {
		t.Fatalf("expected already-refunded deny, got deny=%v dec=%+v", deny, dec)
	}

	// Restore ORD-10086 and verify tier classification (<=500 Confirm, >500 Approval).
	svc.mu.Lock()
	svc.orders["ORD-10086"].Status = "delivered"
	svc.orders["ORD-10086"].RefundID = ""
	svc.mu.Unlock()

	ordLow, _, denyLow := checkWritePreconditions(svc, "buyer-alice", "ORD-10086", "create_refund", now)
	if denyLow {
		t.Fatal("expected ORD-10086 delivered within 7d to pass preconditions")
	}
	kindLow, actLow, _ := classifyApprovalTier(ordLow, "create_refund", "不想要")
	if kindLow != ledger.KindConfirmation || actLow != adkruntime.ApprovalActionConfirm {
		t.Fatalf("expected Confirmation/Confirm for ORD-10086, got %s/%s", kindLow, actLow)
	}

	ordHigh, _, denyHigh := checkWritePreconditions(svc, "buyer-alice", "ORD-10087", "create_refund", now)
	if denyHigh {
		t.Fatal("expected ORD-10087 delivered within 7d to pass preconditions")
	}
	kindHigh, actHigh, _ := classifyApprovalTier(ordHigh, "create_refund", "手表问题")
	if kindHigh != ledger.KindApproval || actHigh != adkruntime.ApprovalActionPendingApproval {
		t.Fatalf("expected Approval/PendingApproval for ORD-10087, got %s/%s", kindHigh, actHigh)
	}

	// Custom workspace RefundAutoLimitCNY (¥100) escalates ¥199 ORD-10086 to Operator Approval.
	kindCap, actCap, sumCap := classifyApprovalTierWithLimit(ordLow, "create_refund", "不想要", "", "", 0, 100)
	if kindCap != ledger.KindApproval || actCap != adkruntime.ApprovalActionPendingApproval || !strings.Contains(sumCap, ">¥100") {
		t.Fatalf("expected Approval (>¥100) for ORD-10086 under custom limit=100, got %s/%s %q", kindCap, actCap, sumCap)
	}
}

func TestTurnOrderWriteGuard_BlocksDualWriteSameTurn(t *testing.T) {
	t.Parallel()

	g := newTurnOrderWriteGuard()
	if prev, dup := g.tryClaim("inv-1", "ORD-10087", "create_return"); dup || prev != "" {
		t.Fatalf("expected first claim on ORD-10087 to succeed, got dup=%v prev=%q", dup, prev)
	}
	if prev, dup := g.tryClaim("inv-1", "ord-10087", "create_refund"); !dup || prev != "create_return" {
		t.Fatalf("expected duplicate same-turn write on ORD-10087 to be blocked, got dup=%v prev=%q", dup, prev)
	}
	if prev, dup := g.tryClaim("inv-1", "ORD-10086", "create_refund"); dup || prev != "" {
		t.Fatalf("expected distinct order ORD-10086 in same turn to succeed, got dup=%v prev=%q", dup, prev)
	}
	if prev, dup := g.tryClaim("inv-2", "ORD-10087", "create_refund"); dup || prev != "" {
		t.Fatalf("expected distinct invocation inv-2 for ORD-10087 to succeed, got dup=%v prev=%q", dup, prev)
	}
}

func TestPresentAfterSalesOptions_SchemaAndFlexibleUnmarshal(t *testing.T) {
	t.Parallel()

	svc := NewService()
	eng := assistant.NewEngine(nil, nil)
	RegisterTools(eng, svc, nil)

	var presentTool assistant.Tool
	found := false
	for _, tl := range eng.BaseTools() {
		if tl.Name() == "present_after_sales_options" {
			presentTool = tl
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected present_after_sales_options tool to be registered")
	}

	var schemaDoc map[string]any
	if err := json.Unmarshal(presentTool.JSONSchema, &schemaDoc); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	props, _ := schemaDoc["properties"].(map[string]any)
	optProp, _ := props["options"].(map[string]any)
	typVal, _ := optProp["type"].(string)
	hasArrayType := typVal == "array"
	if typesSlice, ok := optProp["type"].([]any); ok {
		for _, item := range typesSlice {
			if item == "array" {
				hasArrayType = true
			}
		}
	}
	if !hasArrayType {
		t.Fatalf("expected options property JSON schema to remain array type, got %+v", optProp)
	}

	t.Run("plain string options falls back to defaults without error", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			RecordCard:      func(c map[string]any) { cards = append(cards, c) },
		})
		res, err := presentTool.Execute(ctx, json.RawMessage(`{"order_id":"ORD-10086","options":"退货退款 / 仅退款"}`))
		if err != nil {
			t.Fatalf("Execute plain string options: %v", err)
		}
		if len(cards) != 1 {
			t.Fatalf("expected 1 recorded card, got %d", len(cards))
		}
		opts, ok := cards[0]["options"].([]AfterSalesOption)
		if !ok || len(opts) != 3 {
			t.Fatalf("expected 3 default []AfterSalesOption entries, got ok=%v opts=%+v res=%+v", ok, cards[0]["options"], res)
		}
	})

	t.Run("stringified JSON array options preserves custom entry", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			RecordCard:      func(c map[string]any) { cards = append(cards, c) },
		})
		_, err := presentTool.Execute(ctx, json.RawMessage(`{"order_id":"ORD-10086","options":"[{\"label\":\"极速退款\",\"prompt\":\"申请极速退款\"}]"}`))
		if err != nil {
			t.Fatalf("Execute stringified json array options: %v", err)
		}
		if len(cards) != 1 {
			t.Fatalf("expected 1 recorded card, got %d", len(cards))
		}
		opts, ok := cards[0]["options"].([]AfterSalesOption)
		if !ok || len(opts) != 1 || opts[0].Label != "极速退款" {
			t.Fatalf("expected custom 极速退款 option, got ok=%v opts=%+v", ok, cards[0]["options"])
		}
	})
}
