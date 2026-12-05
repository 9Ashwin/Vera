package ecommerce

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Provider abstracts the external commerce order, shipping, refund, return, and invoice backend.
// Production deployments inject HTTPClient pointing at an independent commerce service;
// unit tests and offline mode fall back to the injectable in-memory Service.
type Provider interface {
	QueryOrder(ctx context.Context, buyerExternalID, orderID string) (Order, error)
	QueryShipping(ctx context.Context, buyerExternalID, orderID string) (map[string]any, error)
	ListOrdersByBuyer(buyerExternalID, tab string) []Order
	BuildProactivePrompts(buyerExternalID string) ProactivePromptsResponse
	CreateRefund(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string) (RefundResult, error)
	CreateRefundWithOptions(ctx context.Context, buyerExternalID, orderID, reason, idempotencyKey string, opts RefundOptions) (RefundResult, error)
	CreateReturn(ctx context.Context, buyerExternalID, orderID, reason string) (ReturnResult, error)
	QueryInvoice(ctx context.Context, buyerExternalID, orderID string) (*InvoiceRecord, error)
	RequestInvoice(ctx context.Context, buyerExternalID string, in InvoiceRequestInput) (InvoiceRecord, error)
	RedFlushInvoice(ctx context.Context, buyerExternalID string, in RedFlushInvoiceInput) (InvoiceRecord, error)
	ListInvoiceProfiles(ctx context.Context, buyerExternalID string) ([]InvoiceProfile, error)
}

var _ Provider = (*Service)(nil)
var _ Provider = (*HTTPClient)(nil)

func hasShippingAnomaly(note string) bool {
	lower := strings.ToLower(strings.TrimSpace(note))
	if lower == "" {
		return false
	}
	for _, kw := range []string{"异常", "滞留", "延误", "停滞", "超期", "delay", "stagnant"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func orderPromptPriority(ord Order, now time.Time) int {
	if ord.FulfillmentState == "fulfillment_uncertain" {
		return 0
	}
	switch ord.Status {
	case "in_transit":
		if hasShippingAnomaly(ord.ShippingNote) {
			return 0
		}
		return 1
	case "pending_shipment", "paid":
		return 2
	case "after_sales", "return_requested", "refund_pending", "return_pending":
		return 3
	case "delivered":
		if ord.WithinReturnWindow(now) {
			return 4
		}
		return 5
	case "refunded":
		return 6
	default:
		return 7
	}
}

// BuildProactivePromptsFromOrders generates lifecycle-aware greeting and quick prompts from a buyer's live orders.
func BuildProactivePromptsFromOrders(orders []Order) ProactivePromptsResponse {
	now := time.Now()
	prompts := make([]ProactivePrompt, 0, 5)
	greeting := "您好！我是 Vera 智能客服助手，可以直接为您查订单、办售后或解答政策。"

	ranked := slices.Clone(orders)
	slices.SortStableFunc(ranked, func(a, b Order) int {
		return orderPromptPriority(a, now) - orderPromptPriority(b, now)
	})

	greetingSet := false
	for _, ord := range ranked {
		if len(prompts) >= 2 {
			break
		}
		prio := orderPromptPriority(ord, now)
		switch ord.Status {
		case "in_transit":
			if prio == 0 {
				if !greetingSet {
					greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）物流存在异常提示，我可以为您加急核查网点状态并给出处理方案。", ord.OrderID, ord.ItemName)
					greetingSet = true
				}
				prompts = append(prompts, ProactivePrompt{
					Label:   fmt.Sprintf("物流异常核查 · %s", ord.OrderID),
					Prompt:  fmt.Sprintf("订单 %s（%s）物流出现异常，帮我核查一下当前状态和处理方案", ord.OrderID, ord.ItemName),
					OrderID: ord.OrderID,
					Kind:    "order",
				})
			} else {
				if !greetingSet {
					greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）正在运输中，我可以帮您实时查询物流进度。", ord.OrderID, ord.ItemName)
					greetingSet = true
				}
				prompts = append(prompts, ProactivePrompt{
					Label:   fmt.Sprintf("查物流 · %s", ord.OrderID),
					Prompt:  fmt.Sprintf("帮我查一下订单 %s 的最新物流进度", ord.OrderID),
					OrderID: ord.OrderID,
					Kind:    "order",
				})
			}
		case "pending_shipment", "paid":
			if ord.FulfillmentState == "fulfillment_uncertain" {
				if !greetingSet {
					greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）已付款但出库履约确认超时，请先由我为您核对库存与履约状态，切勿重复付款。", ord.OrderID, ord.ItemName)
					greetingSet = true
				}
				prompts = append(prompts, ProactivePrompt{
					Label:   fmt.Sprintf("核对履约状态 · %s", ord.OrderID),
					Prompt:  fmt.Sprintf("订单 %s 支付已确认但履约回执超时，请先帮我核对当前履约状态，不要重复扣款", ord.OrderID),
					OrderID: ord.OrderID,
					Kind:    "order",
				})
				continue
			}
			if !greetingSet {
				greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）待发货，我可以帮您查询发货时效或协助修改收货信息。", ord.OrderID, ord.ItemName)
				greetingSet = true
			}
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("催发货/改地址 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("订单 %s（%s）什么时候发货？如果需要修改收货地址怎么处理？", ord.OrderID, ord.ItemName),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		case "after_sales", "return_requested", "refund_pending", "return_pending":
			if !greetingSet {
				greeting = fmt.Sprintf("您好！检测到您的订单 %s（%s）正在售后处理中，我可以帮您查询最新审核与退款进度。", ord.OrderID, ord.ItemName)
				greetingSet = true
			}
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("查售后进度 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("帮我查一下订单 %s 当前的售后退款处理进度", ord.OrderID),
				OrderID: ord.OrderID,
				Kind:    "order",
			})
		case "delivered":
			if ord.WithinReturnWindow(now) {
				prompts = append(prompts, ProactivePrompt{
					Label:   fmt.Sprintf("申请退换 · %s", ord.OrderID),
					Prompt:  fmt.Sprintf("我想了解订单 %s（%s）能否申请退货退款", ord.OrderID, ord.ItemName),
					OrderID: ord.OrderID,
					Kind:    "order",
				})
			} else {
				prompts = append(prompts, ProactivePrompt{
					Label:   fmt.Sprintf("查售后/保修 · %s", ord.OrderID),
					Prompt:  fmt.Sprintf("订单 %s（%s）已过7天无理由期，如遇质量问题如何申请售后或保修？", ord.OrderID, ord.ItemName),
					OrderID: ord.OrderID,
					Kind:    "order",
				})
			}
		case "refunded":
			prompts = append(prompts, ProactivePrompt{
				Label:   fmt.Sprintf("退款到账查询 · %s", ord.OrderID),
				Prompt:  fmt.Sprintf("订单 %s 已退款，款项大概多久原路到账？", ord.OrderID),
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
