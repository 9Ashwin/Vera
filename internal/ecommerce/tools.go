package ecommerce

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
)

type queryOrderInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID such as ORD-10086"`
}

type listBuyerOrdersInput struct {
	Tab string `json:"tab,omitempty" jsonschema:"Optional filter tab: all | pending_shipment | in_transit | delivered | after_sales"`
}

type queryCatalogInput struct {
	Keyword string `json:"keyword,omitempty" jsonschema:"Optional product name or category filter. Leave empty to return the full product catalog in a single call."`
	SKU     string `json:"sku,omitempty" jsonschema:"Optional exact SKU code such as SKU-ANC-PRO. Leave empty to list all products."`
}

type refundInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to refund"`
	Reason  string `json:"reason" jsonschema:"Customer reason for refund"`
}

type returnInput struct {
	OrderID string `json:"order_id" jsonschema:"Order ID to return"`
	Reason  string `json:"reason" jsonschema:"Customer reason for return"`
}

type presentOptionsInput struct {
	OrderID  string               `json:"order_id" jsonschema:"Verified order ID such as ORD-10086"`
	Title    string               `json:"title,omitempty" jsonschema:"Optional card heading"`
	Subtitle string               `json:"subtitle,omitempty" jsonschema:"Optional concise subtitle"`
	Options  AfterSalesOptionList `json:"options,omitempty" jsonschema:"Optional custom list of after-sales resolution option objects; omit to use the default options"`
}

// RegisterTools registers read and write e-commerce tools plus the sequencing & two-tier ADK ApprovalGate on engine.
func RegisterTools(engine *assistant.Engine, ecom Provider, approvals *ledger.ApprovalService) {
	queryOrderTool := assistant.MustNewTool(
		"query_order",
		"Look up an e-commerce order owned by the current Visitor by order_id.",
		func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
			if err != nil {
				return nil, err
			}
			card := OrderCardPayload(ord)
			if tc.RecordCard != nil {
				tc.RecordCard(card)
			}
			return card, nil
		},
	)

	queryShippingTool := assistant.MustNewTool(
		"query_shipping",
		"Look up carrier and shipping tracking status for an order owned by the current Visitor.",
		func(ctx context.Context, in queryOrderInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			res, err := ecom.QueryShipping(ctx, tc.BuyerExternalID, in.OrderID)
			if err == nil && tc.RecordCard != nil {
				if ord, oErr := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID); oErr == nil {
					tc.RecordCard(OrderCardPayload(ord))
					tc.RecordCard(LogisticsTimelineCardPayload(ord, res))
				}
			}
			return res, err
		},
	)

	presentOptionsTool := assistant.MustNewTool(
		"present_after_sales_options",
		"Present a structured interactive after-sales resolution options card (return/refund/specialist) for a SINGLE verified order_id that the Visitor has already explicitly identified. Leave options omitted to use standard defaults. NEVER call this during multi-order disambiguation when candidate OrderCards are already attached.",
		func(ctx context.Context, in presentOptionsInput) (map[string]any, error) {
			tc, _ := assistant.TurnContextFrom(ctx)
			ord, err := ecom.QueryOrder(ctx, tc.BuyerExternalID, in.OrderID)
			if err != nil {
				return nil, err
			}
			card := AfterSalesOptionsCardPayload(ord, in.Title, in.Subtitle, []AfterSalesOption(in.Options))
			if tc.RecordCard != nil {
				tc.RecordCard(card)
			}
			return map[string]any{
				"status":   "presented",
				"order_id": ord.OrderID,
				"card":     card,
			}, nil
		},
	)

	createRefundTool := assistant.MustNewTool(
		"create_refund",
		"Request a refund (including return-and-refund) for a delivered order. Always requires Confirmation (<= 500 CNY) or Operator Approval (> 500 CNY). NEVER call both create_refund and create_return for the same order.",
		func(_ context.Context, in refundInput) (map[string]any, error) {
			// Intercepted by ADK ApprovalGate BeforeToolCallback before execution.
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	createReturnTool := assistant.MustNewTool(
		"create_return",
		"Request a return-only authorization without refund for a delivered order. Requires Confirmation or Operator Approval. NEVER call together with create_refund for the same order.",
		func(_ context.Context, in returnInput) (map[string]any, error) {
			return map[string]any{"status": "intercepted", "order_id": in.OrderID}, nil
		},
	)

	queryCatalogTool := assistant.MustNewTool(
		"query_product_catalog",
		"Look up live storefront products, pricing, specs, warehouse stock, and warranties. Omit keyword and sku to fetch the entire catalog in one call instead of retrying multiple keyword searches.",
		func(ctx context.Context, in queryCatalogInput) (map[string]any, error) {
			sp, ok := ecom.(StorefrontProvider)
			if !ok {
				return map[string]any{"items": []CatalogItem{}}, nil
			}
			items, err := sp.ListCatalog(ctx)
			if err != nil {
				return nil, err
			}
			sku := strings.TrimSpace(strings.ToUpper(in.SKU))
			kw := strings.TrimSpace(strings.ToLower(in.Keyword))
			filtered := make([]CatalogItem, 0, len(items))
			for _, it := range items {
				if sku != "" && !strings.EqualFold(it.SKU, sku) {
					continue
				}
				if kw != "" {
					hay := strings.ToLower(it.SKU + " " + it.ItemName + " " + it.Subtitle + " " + it.Description + " " + it.Category)
					if !strings.Contains(hay, kw) {
						continue
					}
				}
				filtered = append(filtered, it)
			}
			if len(filtered) == 0 {
				filtered = items
			}
			return map[string]any{"items": filtered, "total": len(filtered)}, nil
		},
	)

	listOrdersTool := assistant.MustNewTool(
		"list_buyer_orders",
		"List orders belonging to the current verified Visitor (safe read-only lookup when order_id is unknown or ambiguous).",
		func(ctx context.Context, in listBuyerOrdersInput) (map[string]any, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok || strings.TrimSpace(tc.BuyerExternalID) == "" {
				return map[string]any{"orders": []map[string]any{}, "total": 0}, nil
			}
			orders := ecom.ListOrdersByBuyer(tc.BuyerExternalID, in.Tab)
			now := time.Now()
			items := make([]map[string]any, 0, len(orders))
			for _, ord := range orders {
				item := map[string]any{
					"order_id":      ord.OrderID,
					"sku":           ord.SKU,
					"item_name":     ord.ItemName,
					"amount_cny":    ord.AmountCNY,
					"status":        ord.Status,
					"shipping_note": ord.ShippingNote,
				}
				if !ord.DeliveredAt.IsZero() {
					item["delivered_at"] = ord.DeliveredAt.Format(time.RFC3339)
					if ord.Status == "delivered" {
						item["within_7day_return_window"] = ord.WithinReturnWindow(now)
					}
				}
				items = append(items, item)
			}
			return map[string]any{"orders": items, "total": len(items)}, nil
		},
	)

	for _, t := range []assistant.Tool{listOrdersTool, queryCatalogTool, queryOrderTool, queryShippingTool, presentOptionsTool, createRefundTool, createReturnTool} {
		engine.RegisterTool(t)
	}

	engine.RegisterContextProvider(NewOrderPrefetchContextProvider(ecom))
	engine.SetApprovalGate(newApprovalGate(ecom, approvals))
}

func newApprovalGate(ecom Provider, approvals *ledger.ApprovalService) adkruntime.ApprovalGate {
	writeGuard := newTurnOrderWriteGuard()
	return func(ctx agent.Context, toolName string, args map[string]any) (adkruntime.ApprovalDecision, error) {
		if toolName != "create_refund" && toolName != "create_return" {
			return adkruntime.ApprovalDecision{Action: adkruntime.ApprovalActionAllow}, nil
		}

		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok {
			return adkruntime.ApprovalDecision{}, fmt.Errorf("missing turn context for write tool %s", toolName)
		}

		orderID := ""
		if v, exists := args["order_id"]; exists && v != nil {
			orderID = fmt.Sprint(v)
		}
		reason := ""
		if v, exists := args["reason"]; exists && v != nil {
			reason = fmt.Sprint(v)
		}

		ord, denyDecision, hasDeny := checkWritePreconditions(ecom, tc.BuyerExternalID, orderID, toolName, time.Now())
		if hasDeny {
			return denyDecision, nil
		}
		if prevTool, dup := writeGuard.tryClaim(ctx.InvocationID(), ord.OrderID, toolName); dup {
			return adkruntime.ApprovalDecision{
				Action:  adkruntime.ApprovalActionDeny,
				Message: fmt.Sprintf("An after-sales request (%s) for order %s was already submitted in this turn; do not call both create_return and create_refund for the same order.", prevTool, ord.OrderID),
			}, nil
		}

		kind, action, summary := classifyApprovalTier(ord, toolName, reason)

		rec, err := approvals.RequestApproval(
			ctx,
			tc.WorkspaceID,
			tc.ConversationID,
			kind,
			ctx.FunctionCallID(),
			toolName,
			summary,
			args,
			tc.BuyerExternalID,
		)
		if err != nil {
			return adkruntime.ApprovalDecision{}, err
		}

		appID := uuid.UUID(rec.ID.Bytes).String()
		if tc.SetOutcome != nil {
			tc.SetOutcome("awaiting_approval")
		}
		if tc.EmitCustom != nil {
			tc.EmitCustom("APPROVAL_REQUIRED", map[string]any{
				"approval_id":  appID,
				"kind":         string(kind),
				"tool_name":    toolName,
				"order_id":     ord.OrderID,
				"item_name":    ord.ItemName,
				"order_status": ord.Status,
				"amount_cny":   ord.AmountCNY,
				"summary":      summary,
			})
		}

		return adkruntime.ApprovalDecision{
			Action:     action,
			ApprovalID: appID,
			Kind:       string(kind),
			Summary:    summary,
			Message:    summary,
		}, nil
	}
}

func checkWritePreconditions(ecom Provider, buyerExternalID, orderID, toolName string, now time.Time) (Order, adkruntime.ApprovalDecision, bool) {
	ord, err := ecom.QueryOrder(context.Background(), buyerExternalID, orderID)
	if err != nil {
		return Order{}, adkruntime.ApprovalDecision{
			Action:  adkruntime.ApprovalActionDeny,
			Message: err.Error(),
		}, true
	}
	if ord.Status == "refunded" || ord.Status == "return_requested" {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s already has active/completed after-sales status (%s, refund_id=%s); duplicate %s denied",
				ord.OrderID, ord.Status, ord.RefundID, toolName),
		}, true
	}
	if ord.Status != "delivered" {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s status is %q (not delivered); self-service %s only applies to delivered orders—check logistics or offer escalate_to_human instead",
				ord.OrderID, ord.Status, toolName),
		}, true
	}
	if !ord.DeliveredAt.IsZero() && !ord.WithinReturnWindow(now) {
		return Order{}, adkruntime.ApprovalDecision{
			Action: adkruntime.ApprovalActionDeny,
			Message: fmt.Sprintf("order %s has exceeded the 7-day no-reason return window (delivered_at=%s); explain official policy and offer escalate_to_human only if reporting a quality defect or requesting manual review",
				ord.OrderID, ord.DeliveredAt.Format("2006-01-02")),
		}, true
	}
	return ord, adkruntime.ApprovalDecision{}, false
}

func classifyApprovalTier(ord Order, toolName, reason string) (ledger.ApprovalKind, adkruntime.ApprovalAction, string) {
	_ = toolName
	if ord.AmountCNY > ledger.AutonomousRefundLimitCNY {
		return ledger.KindApproval,
			adkruntime.ApprovalActionPendingApproval,
			fmt.Sprintf("超限额人工审批（>¥%.0f）：订单 %s（%s，金额 ¥%.2f，原因：%s）",
				ledger.AutonomousRefundLimitCNY, ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
	}
	return ledger.KindConfirmation,
		adkruntime.ApprovalActionConfirm,
		fmt.Sprintf("申请退款/退货：订单 %s（%s，金额 ¥%.2f，原因：%s）", ord.OrderID, ord.ItemName, ord.AmountCNY, reason)
}

type turnOrderWriteGuard struct {
	mu   sync.Mutex
	seen map[string]string
}

func newTurnOrderWriteGuard() *turnOrderWriteGuard {
	return &turnOrderWriteGuard{seen: make(map[string]string)}
}

func (g *turnOrderWriteGuard) tryClaim(invID, orderID, toolName string) (string, bool) {
	inv := strings.TrimSpace(invID)
	ord := strings.ToUpper(strings.TrimSpace(orderID))
	if inv == "" || ord == "" {
		return "", false
	}
	key := inv + ":" + ord
	g.mu.Lock()
	defer g.mu.Unlock()
	if prev, ok := g.seen[key]; ok {
		return prev, true
	}
	if len(g.seen) > 256 {
		clear(g.seen)
	}
	g.seen[key] = toolName
	return "", false
}
