package ecommerce_test

import (
	"context"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/ecommerce"
)

func TestNewOrderPrefetchContextProvider(t *testing.T) {
	t.Parallel()

	svc := ecommerce.NewService()
	provider := ecommerce.NewOrderPrefetchContextProvider(svc)

	t.Run("skips during eval runs", func(t *testing.T) {
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			IsEval:          true,
		})
		block, err := provider(ctx, "帮我退 ORD-10086")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if block != "" {
			t.Fatalf("expected empty block during eval, got %q", block)
		}
	})

	t.Run("skips during eval runs even with RecordCard", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			IsEval:          true,
			RecordCard: func(card map[string]any) {
				cards = append(cards, card)
			},
		})
		block, err := provider(ctx, "前几天买的东西不想要了，帮我退了吧")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if block != "" || len(cards) != 0 {
			t.Fatalf("expected zero cards during eval, got block=%q cards=%+v", block, cards)
		}
	})

	t.Run("skips anonymous guest sessions", func(t *testing.T) {
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "guest-1234",
		})
		block, err := provider(ctx, "帮我查订单 ORD-10086")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if block != "" {
			t.Fatalf("expected empty block for guest, got %q", block)
		}
	})

	t.Run("prefetches verified explicit order and emits card", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			RecordCard: func(card map[string]any) {
				cards = append(cards, card)
			},
		})
		block, err := provider(ctx, "是那个耳机 ORD-10086，帮我退货")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(block, "ORD-10086") || !strings.Contains(block, "无线降噪耳机") {
			t.Fatalf("expected verified ORD-10086 details in block, got %q", block)
		}
		if len(cards) != 1 || cards[0]["order_id"] != "ORD-10086" {
			t.Fatalf("expected emitted OrderCard for ORD-10086, got %+v", cards)
		}
		if sel, _ := cards[0]["selectable"].(bool); sel {
			t.Fatalf("expected explicit verified OrderCard to remain non-selectable, got %+v", cards[0])
		}
	})

	t.Run("blocks cross-buyer order prefetch", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-bob",
			RecordCard: func(card map[string]any) {
				cards = append(cards, card)
			},
		})
		block, err := provider(ctx, "帮我查 ORD-10086")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if block != "" || len(cards) != 0 {
			t.Fatalf("expected zero cross-buyer leak, got block=%q cards=%+v", block, cards)
		}
	})

	t.Run("prefetches buyer recent orders and emits selectable cards on ambiguous refund intent", func(t *testing.T) {
		var cards []map[string]any
		ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
			BuyerExternalID: "buyer-alice",
			RecordCard: func(card map[string]any) {
				cards = append(cards, card)
			},
		})
		block, err := provider(ctx, "前几天买的东西不想要了，帮我退了吧")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(block, "ORD-10086") || !strings.Contains(block, "ORD-10087") {
			t.Fatalf("expected recent orders list for buyer-alice, got %q", block)
		}
		if !strings.Contains(block, "clickable OrderCards for the top candidate orders") {
			t.Fatalf("expected disambiguation card header in block, got %q", block)
		}
		if !strings.Contains(block, "present_after_sales_options") {
			t.Fatalf("expected disambiguation block to forbid premature present_after_sales_options calls, got %q", block)
		}
		if len(cards) == 0 || len(cards) > 3 {
			t.Fatalf("expected 1..3 candidate OrderCards, got %d (%+v)", len(cards), cards)
		}
		first := cards[0]
		if sel, _ := first["selectable"].(bool); !sel {
			t.Fatalf("expected candidate OrderCard selectable=true, got %+v", first)
		}
		if first["select_label"] != "选择此订单" {
			t.Fatalf("select_label = %v, want 选择此订单", first["select_label"])
		}
		prompt, _ := first["select_prompt"].(string)
		if !strings.Contains(prompt, "办理退货退款") {
			t.Fatalf("select_prompt = %q, expected refund prompt", prompt)
		}
		// Active orders must be prioritized ahead of already-refunded orders.
		if cards[0]["status"] == "refunded" {
			t.Fatalf("expected active order prioritized ahead of refunded order, got %+v", cards)
		}
	})
}
