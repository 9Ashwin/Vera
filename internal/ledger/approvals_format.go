package ledger

import (
	"encoding/json"
	"fmt"
	"strings"
)

func formatApprovalFallback(summary string) string {
	s := strings.TrimSpace(summary)
	if s == "" {
		return "已为您完成处理。"
	}
	return fmt.Sprintf("已为您完成处理（%s）。", s)
}

func formatApprovalExecutionReply(toolName, summary string, resJSON []byte) string {
	if len(resJSON) == 0 {
		return formatApprovalFallback(summary)
	}
	var payload map[string]any
	if err := json.Unmarshal(resJSON, &payload); err != nil || len(payload) == 0 {
		return formatApprovalFallback(summary)
	}

	switch strings.TrimSpace(toolName) {
	case "create_refund":
		return formatRefundReply(payload, summary)
	case "create_return":
		return formatReturnReply(payload, summary)
	case "request_invoice":
		return formatInvoiceReply(payload, summary)
	default:
		return formatApprovalFallback(summary)
	}
}

func formatRefundReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	refundID := stringArg(payload, "refund_id")
	amount := floatArg(payload, "amount_cny", "amount", "refund_amount")
	if orderID == "" && refundID == "" && amount <= 0 {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	b.WriteString("退款已办理完成")
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if refundID != "" {
		b.WriteString("（退款单号 ")
		b.WriteString(refundID)
		b.WriteString("）")
	}
	if amount > 0 {
		fmt.Fprintf(&b, "，共退回 ¥%.2f", amount)
	}

	var parts []string
	var couponRestored bool
	if rawBD, ok := payload["refund_breakdown"].(map[string]any); ok {
		if cash := floatArg(rawBD, "cash_refund_cny"); cash > 0 {
			parts = append(parts, fmt.Sprintf("原路退回 ¥%.2f", cash))
		}
		if bal := floatArg(rawBD, "balance_refund_cny"); bal > 0 {
			parts = append(parts, fmt.Sprintf("账户余额返还 ¥%.2f", bal))
		}
		couponStatus := stringArg(rawBD, "coupon_restore_status")
		couponRestored = couponStatus == "unlocked" || couponStatus == "restored"
	}
	if len(parts) > 0 {
		b.WriteString("（")
		b.WriteString(strings.Join(parts, "、"))
		b.WriteString("）")
	}
	if couponRestored {
		b.WriteString("，优惠券已按规则返还")
	}
	b.WriteString("，预计 1–3 个工作日到账。")
	return b.String()
}

func formatReturnReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	returnID := stringArg(payload, "return_id")
	addr := stringArg(payload, "return_address")
	if orderID == "" && returnID == "" {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	b.WriteString("退货申请已受理")
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if returnID != "" {
		b.WriteString("（退货单号 ")
		b.WriteString(returnID)
		b.WriteString("）")
	}
	if addr != "" {
		b.WriteString("，请将商品寄回：")
		b.WriteString(addr)
	}
	b.WriteString("，仓库验收后将为您安排退款。")
	return b.String()
}

func formatInvoiceReply(payload map[string]any, summary string) string {
	orderID := stringArg(payload, "order_id")
	invID := stringArg(payload, "invoice_id")
	title := stringArg(payload, "title")
	amount := floatArg(payload, "amount_cny")
	email := stringArg(payload, "email")
	status := stringArg(payload, "status")
	if orderID == "" && invID == "" && title == "" {
		return formatApprovalFallback(summary)
	}

	var b strings.Builder
	if strings.EqualFold(status, "issued") {
		b.WriteString("电子发票已开具完成")
	} else {
		b.WriteString("电子发票申请已受理")
	}
	if orderID != "" {
		b.WriteString("：订单 ")
		b.WriteString(orderID)
	}
	if invID != "" {
		b.WriteString("（发票单号 ")
		b.WriteString(invID)
		b.WriteString("）")
	}
	if title != "" {
		b.WriteString("，抬头：")
		b.WriteString(title)
	}
	if amount > 0 {
		fmt.Fprintf(&b, "，开票金额 ¥%.2f", amount)
	}
	if email != "" {
		b.WriteString("，将发送至 ")
		b.WriteString(email)
	}
	b.WriteString("。")
	return b.String()
}
