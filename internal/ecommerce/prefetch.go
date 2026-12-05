package ecommerce

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/telemetry"
)

var (
	prefetchOrderIDRe = regexp.MustCompile(`(?i)\b((?:ORD|GLB|SF)-[A-Z0-9-]+)\b`)

	orderIntentKeywords = []string{
		"订单", "退货", "退款", "退了", "物流", "快递", "发货", "发票", "破损", "坏了",
		"不想要", "换货", "保价", "差价", "买错", "签收", "order", "refund", "return",
		"shipping", "track", "invoice", "damaged", "exchange", "warranty",
	}

	refundIntentKeywords = []string{
		"退货", "退款", "退了", "不想要", "买错", "换货", "破损", "坏了",
		"refund", "return", "exchange", "damaged",
	}

	invoiceIntentKeywords = []string{
		"发票", "专票", "普票", "开票", "抬头", "税号", "invoice", "receipt", "vat",
	}
)

// NewOrderPrefetchContextProvider preloads verified order facts in parallel with KB/memory lookup
// for live buyer turns so the LLM does not spend an extra serial tool roundtrip on list/query calls.
// Offline evaluation runs (tc.IsEval == true) are skipped so tool-grounding benchmarks continue to
// verify explicit model tool invocation.
func NewOrderPrefetchContextProvider(svc Provider) assistant.ContextProvider {
	return func(ctx context.Context, userMessage string) (string, error) {
		if svc == nil {
			return "", nil
		}
		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok || tc.IsEval {
			return "", nil
		}
		buyerID := strings.TrimSpace(tc.BuyerExternalID)
		if buyerID == "" || strings.HasPrefix(strings.ToLower(buyerID), "guest-") {
			return "", nil
		}

		ctx, obsSpan := telemetry.StartChildObservation(ctx, "order-prefetch", "retriever", userMessage, "")
		now := time.Now()
		explicitIDs := extractDistinctOrderIDs(userMessage, 3)
		if len(explicitIDs) > 0 {
			lines := make([]string, 0, len(explicitIDs))
			for _, id := range explicitIDs {
				ord, err := svc.QueryOrder(ctx, buyerID, id)
				if err != nil {
					continue
				}
				if tc.RecordCard != nil {
					tc.RecordCard(OrderCardPayload(ord))
				}
				lines = append(lines, formatPrefetchedOrderLine(ord, now))
			}
			if len(lines) == 0 {
				telemetry.FinishChildObservation(obsSpan, "explicit=miss", nil)
				return "", nil
			}
			telemetry.FinishChildObservation(obsSpan, fmt.Sprintf("explicit_orders=%d", len(lines)), nil)
			return "[Verified Prefetched Order Context — already verified for this buyer, do not call query_order again for these orders]\n" +
				strings.Join(lines, "\n"), nil
		}

		if !hasOrderIntent(userMessage) {
			telemetry.FinishChildObservation(obsSpan, "no_order_intent", nil)
			return "", nil
		}

		orders := svc.ListOrdersByBuyer(buyerID, "all")
		if len(orders) == 0 {
			telemetry.FinishChildObservation(obsSpan, "buyer_orders=0", nil)
			return "", nil
		}

		prioritized := prioritizeOrdersForDisambiguation(orders, userMessage)
		english := isLikelyEnglishQuery(userMessage)
		selectLabel := "选择此订单"
		if english {
			selectLabel = "Select order"
		}
		cardLimit := min(len(prioritized), 3)
		if tc.RecordCard != nil {
			for _, ord := range prioritized[:cardLimit] {
				card := OrderCardPayload(ord)
				card["selectable"] = true
				card["select_label"] = selectLabel
				card["select_prompt"] = buildOrderSelectPrompt(ord, userMessage, english)
				tc.RecordCard(card)
			}
		}

		limit := min(len(prioritized), 5)
		lines := make([]string, 0, limit)
		for _, ord := range prioritized[:limit] {
			lines = append(lines, formatPrefetchedOrderLine(ord, now))
		}
		telemetry.FinishChildObservation(obsSpan, fmt.Sprintf("candidate_orders=%d cards=%d", len(lines), cardLimit), nil)

		if len(prioritized) > 1 {
			return "[Verified Prefetched Buyer Orders — clickable OrderCards for the top candidate orders are ALREADY attached below your reply in the customer's chat UI. Do NOT call list_buyer_orders, query_order, or present_after_sales_options on this turn — wait for the customer to pick an order first. Do NOT list order IDs, product names, prices, or dates in prose unless the customer explicitly asks to compare/list them. Reply with ONE crisp clarifying sentence (<=35 Chinese chars or <=18 English words) inviting the customer to tap a card below or reply with the order ID.]\n" +
				strings.Join(lines, "\n"), nil
		}
		return "[Verified Prefetched Buyer Orders — the OrderCard for this buyer's order is ALREADY attached below your reply. Keep prose to 1-2 short sentences citing the order_id and concrete next step.]\n" +
			strings.Join(lines, "\n"), nil
	}
}

func prioritizeOrdersForDisambiguation(orders []Order, userMessage string) []Order {
	lower := strings.ToLower(userMessage)
	isRefund := false
	for _, kw := range refundIntentKeywords {
		if strings.Contains(lower, kw) {
			isRefund = true
			break
		}
	}
	var delivered, activeOther, refunded []Order
	for _, ord := range orders {
		st := strings.ToLower(strings.TrimSpace(ord.Status))
		switch st {
		case "refunded":
			refunded = append(refunded, ord)
		case "delivered":
			delivered = append(delivered, ord)
		default:
			activeOther = append(activeOther, ord)
		}
	}
	if isRefund {
		// Refund/return inquiries prioritize delivered orders first so canonical return candidates stay visible.
		out := append(delivered, activeOther...)
		return append(out, refunded...)
	}
	out := append(activeOther, delivered...)
	return append(out, refunded...)
}

func isLikelyEnglishQuery(text string) bool {
	var latin, cjk int
	for _, r := range text {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF:
			cjk++
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			latin++
		}
	}
	return latin > 0 && cjk == 0
}

func buildOrderSelectPrompt(ord Order, userMessage string, english bool) string {
	lower := strings.ToLower(userMessage)
	for _, kw := range refundIntentKeywords {
		if strings.Contains(lower, kw) {
			if english {
				return fmt.Sprintf("Please help me process a return/refund for order %s (%s)", ord.OrderID, ord.ItemName)
			}
			return fmt.Sprintf("请帮我给订单 %s（%s）办理退货退款", ord.OrderID, ord.ItemName)
		}
	}
	for _, kw := range invoiceIntentKeywords {
		if strings.Contains(lower, kw) {
			if english {
				return fmt.Sprintf("Please help me with an invoice for order %s (%s)", ord.OrderID, ord.ItemName)
			}
			return fmt.Sprintf("请帮我给订单 %s（%s）办理开票", ord.OrderID, ord.ItemName)
		}
	}
	if english {
		return fmt.Sprintf("Please check order %s (%s) for me", ord.OrderID, ord.ItemName)
	}
	return fmt.Sprintf("请帮我查看订单 %s（%s）的详情", ord.OrderID, ord.ItemName)
}

func extractDistinctOrderIDs(text string, limit int) []string {
	matches := prefetchOrderIDRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, min(len(matches), limit))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		id := strings.ToUpper(strings.TrimSpace(m[1]))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func hasOrderIntent(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, kw := range orderIntentKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func formatPrefetchedOrderLine(ord Order, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- %s | item=%s | amount=¥%.2f | status=%s", ord.OrderID, ord.ItemName, ord.AmountCNY, ord.Status)
	if !ord.DeliveredAt.IsZero() {
		fmt.Fprintf(&b, " | delivered_at=%s", ord.DeliveredAt.Format("2006-01-02"))
		if ord.Status == "delivered" {
			fmt.Fprintf(&b, " | within_7day_return_window=%v", ord.WithinReturnWindow(now))
		}
	}
	if ord.FulfillmentState != "" && ord.FulfillmentState != "normal" {
		fmt.Fprintf(&b, " | fulfillment_state=%s", ord.FulfillmentState)
	}
	if ord.PaymentBreakdown != nil && (ord.PaymentBreakdown.CouponDiscountCNY > 0 || ord.PaymentBreakdown.BalanceDeductedCNY > 0) {
		fmt.Fprintf(&b, " | subtotal=¥%.2f coupon=-¥%.2f balance=-¥%.2f cash_paid=¥%.2f",
			ord.PaymentBreakdown.SubtotalCNY, ord.PaymentBreakdown.CouponDiscountCNY,
			ord.PaymentBreakdown.BalanceDeductedCNY, ord.PaymentBreakdown.CashPaidCNY)
	}
	if len(ord.Parcels) > 1 {
		fmt.Fprintf(&b, " | parcels=%d", len(ord.Parcels))
	}
	if ord.Status == "delivered" && ActualPaidCNY(ord) > 0 {
		fmt.Fprintf(&b, " | buyer_self_confirm=%v", ActualPaidCNY(ord) <= 500)
	}
	if strings.TrimSpace(ord.Carrier) != "" {
		fmt.Fprintf(&b, " | carrier=%s", ord.Carrier)
	}
	if strings.TrimSpace(ord.TrackingNo) != "" {
		fmt.Fprintf(&b, " | tracking_no=%s", ord.TrackingNo)
	}
	if strings.TrimSpace(ord.ShippingNote) != "" {
		fmt.Fprintf(&b, " | note=%s", ord.ShippingNote)
	}
	return b.String()
}
