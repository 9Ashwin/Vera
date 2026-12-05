package ecommerce

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
)

var (
	prefetchOrderIDRe = regexp.MustCompile(`(?i)\b((?:ORD|GLB|SF)-[A-Z0-9-]+)\b`)

	orderIntentKeywords = []string{
		"订单", "退货", "退款", "退了", "物流", "快递", "发货", "发票", "破损", "坏了",
		"不想要", "换货", "保价", "差价", "买错", "签收", "order", "refund", "return",
		"shipping", "track", "invoice", "damaged", "exchange", "warranty",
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
				return "", nil
			}
			return "[Verified Prefetched Order Context — already verified for this buyer, do not call query_order again for these orders]\n" +
				strings.Join(lines, "\n"), nil
		}

		if !hasOrderIntent(userMessage) {
			return "", nil
		}

		orders := svc.ListOrdersByBuyer(buyerID, "all")
		if len(orders) == 0 {
			return "", nil
		}
		limit := min(len(orders), 5)
		lines := make([]string, 0, limit)
		for _, ord := range orders[:limit] {
			lines = append(lines, formatPrefetchedOrderLine(ord, now))
		}
		return "[Verified Prefetched Buyer Orders — already verified, do not call list_buyer_orders again unless a filtered tab is needed]\n" +
			strings.Join(lines, "\n"), nil
	}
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
	if ord.Status == "delivered" && ord.AmountCNY > 0 {
		fmt.Fprintf(&b, " | buyer_self_confirm=%v", ord.AmountCNY <= 500)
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
