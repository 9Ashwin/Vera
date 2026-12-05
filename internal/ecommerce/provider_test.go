package ecommerce

import (
	"strings"
	"testing"
	"time"
)

func TestBuildProactivePromptsFromOrders_LifecycleRanking(t *testing.T) {
	t.Parallel()

	now := time.Now()
	expiredAt := now.Add(-15 * 24 * time.Hour)
	recentAt := now.Add(-2 * 24 * time.Hour)

	orders := []Order{
		{OrderID: "ORD-REF", ItemName: "数据线", Status: "refunded"},
		{OrderID: "ORD-OLD", ItemName: "旧耳机", Status: "delivered", DeliveredAt: expiredAt},
		{OrderID: "ORD-PEND", ItemName: "便携咖啡机", Status: "pending_shipment"},
		{OrderID: "ORD-ANOM", ItemName: "智能手表", Status: "in_transit", ShippingNote: "网点滞留异常，超48小时未更新"},
	}

	resp := BuildProactivePromptsFromOrders(orders)
	if !strings.Contains(resp.Greeting, "ORD-ANOM") || !strings.Contains(resp.Greeting, "异常") {
		t.Fatalf("expected abnormal transit greeting for ORD-ANOM, got %q", resp.Greeting)
	}
	if len(resp.Prompts) != 5 {
		t.Fatalf("expected 2 order + 3 base prompts = 5, got %d", len(resp.Prompts))
	}
	if resp.Prompts[0].OrderID != "ORD-ANOM" || !strings.Contains(resp.Prompts[0].Label, "物流异常核查") {
		t.Fatalf("expected abnormal transit first, got %+v", resp.Prompts[0])
	}
	if resp.Prompts[1].OrderID != "ORD-PEND" || !strings.Contains(resp.Prompts[1].Label, "催发货/改地址") {
		t.Fatalf("expected pending_shipment second, got %+v", resp.Prompts[1])
	}

	// Verify delivered window & return_requested & empty orders cases.
	afterSalesResp := BuildProactivePromptsFromOrders([]Order{
		{OrderID: "ORD-RMA", ItemName: "机械键盘", Status: "return_requested"},
		{OrderID: "ORD-EXP", ItemName: "老款香薰", Status: "delivered", DeliveredAt: expiredAt},
	})
	if !strings.Contains(afterSalesResp.Prompts[0].Label, "查售后进度 · ORD-RMA") {
		t.Fatalf("expected return_requested prompt first, got %+v", afterSalesResp.Prompts[0])
	}
	if !strings.Contains(afterSalesResp.Prompts[1].Label, "查售后/保修 · ORD-EXP") {
		t.Fatalf("expected expired delivered warranty prompt second, got %+v", afterSalesResp.Prompts[1])
	}

	withinResp := BuildProactivePromptsFromOrders([]Order{
		{OrderID: "ORD-OK", ItemName: "头戴耳机", Status: "delivered", DeliveredAt: recentAt},
	})
	if !strings.Contains(withinResp.Prompts[0].Label, "申请退换 · ORD-OK") {
		t.Fatalf("expected within-window return prompt, got %+v", withinResp.Prompts[0])
	}

	emptyResp := BuildProactivePromptsFromOrders(nil)
	if len(emptyResp.Prompts) != 3 || emptyResp.Prompts[2].Kind != "handoff" {
		t.Fatalf("expected 3 policy/handoff prompts when no orders exist, got %+v", emptyResp.Prompts)
	}
}
