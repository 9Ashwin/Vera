package ecommerce

import (
	"context"
	"fmt"
)

// Provider abstracts the external commerce order, shipping, refund, and return backend.
// Production deployments inject HTTPClient pointing at an independent commerce service;
// unit tests and offline mode fall back to the injectable in-memory Service.
type Provider interface {
	QueryOrder(ctx context.Context, buyerExternalID, orderID string) (Order, error)
	QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error)
	ListOrdersByBuyer(buyerExternalID, tab string) []Order
	BuildProactivePrompts(buyerExternalID string) ProactivePromptsResponse
	CreateRefund(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error)
	CreateReturn(ctx context.Context, buyerExternalID, orderID, reason string) (ReturnResult, error)
}

var _ Provider = (*Service)(nil)
var _ Provider = (*HTTPClient)(nil)

// BuildProactivePromptsFromOrders generates contextual greeting and quick prompts from a buyer's live orders.
func BuildProactivePromptsFromOrders(orders []Order) ProactivePromptsResponse {
	prompts := make([]ProactivePrompt, 0, 5)
	greeting := "您好！我是 Vera 智能客服助手，可以直接为您查订单、办售后或解答政策。"

	for _, ord := range orders {
		if len(prompts) >= 2 {
			break
		}
		switch ord.Status {
		case "in_transit":
			greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）正在运输中，我可以帮您实时查询物流进度。", ord.OrderID, ord.ItemName)
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("查物流 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("帮我查一下订单 %s 的最新物流进度", ord.OrderID),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		case "delivered":
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("申请退换 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("我想了解订单 %s（%s）能否申请退货退款", ord.OrderID, ord.ItemName),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		}
	}

	prompts = append(prompts,
		ProactivePrompt{Label: "运费险怎么赔付？", Prompt: "请问运费险和退货运费补贴规则是什么？", Kind: "policy"},
		ProactivePrompt{Label: "如何补开发票？", Prompt: "订单签收后怎么申请补开电子发票？", Kind: "policy"},
		ProactivePrompt{Label: "转人工客服", Prompt: "我需要转人工客服", Kind: "handoff"},
	)

	return ProactivePromptsResponse{
		Greeting: greeting,
		Prompts:  prompts,
	}
}
