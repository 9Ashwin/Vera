package ledger

import (
	"strings"
	"testing"
)

func TestFormatApprovalExecutionReply(t *testing.T) {
	tests := []struct {
		name     string
		tool     string
		summary  string
		raw      string
		contains []string
	}{
		{
			name: "create_refund cash full",
			tool: "create_refund",
			raw: `{
				"refund_id":"RF-ORD-10087-28213",
				"order_id":"ORD-10087",
				"amount_cny":1299,
				"refund_breakdown":{"cash_refund_cny":1299,"balance_refund_cny":0,"coupon_restore_status":"none"},
				"status":"refunded"
			}`,
			contains: []string{"退款已办理完成", "ORD-10087", "RF-ORD-10087-28213", "¥1299.00", "原路退回 ¥1299.00", "到账"},
		},
		{
			name: "create_refund mixed balance and coupon",
			tool: "create_refund",
			raw: `{
				"refund_id":"RF-50001",
				"order_id":"ORD-50001",
				"amount_cny":598,
				"refund_breakdown":{"cash_refund_cny":498,"balance_refund_cny":100,"coupon_restore_status":"restored"}
			}`,
			contains: []string{"ORD-50001", "共退回 ¥598.00", "原路退回 ¥498.00", "账户余额返还 ¥100.00", "优惠券已按规则返还"},
		},
		{
			name: "create_return with return address",
			tool: "create_return",
			raw: `{
				"return_id":"RT-10087",
				"order_id":"ORD-10087",
				"return_address":"上海市浦东新区张江售后仓 1 号门"
			}`,
			contains: []string{"退货申请已受理", "ORD-10087", "RT-10087", "上海市浦东新区张江售后仓 1 号门"},
		},
		{
			name: "request_invoice issued",
			tool: "request_invoice",
			raw: `{
				"invoice_id":"INV-10086",
				"order_id":"ORD-10086",
				"title":"个人",
				"amount_cny":199,
				"status":"issued",
				"email":"buyer@example.com"
			}`,
			contains: []string{"电子发票已开具完成", "ORD-10086", "INV-10086", "抬头：个人", "¥199.00", "buyer@example.com"},
		},
		{
			name:     "unknown tool never leaks raw json",
			tool:     "custom_action",
			summary:  "专员复核操作",
			raw:      `{"secret_key":"abc","internal_id":42}`,
			contains: []string{"已为您完成处理（专员复核操作）"},
		},
		{
			name:     "malformed json falls back cleanly",
			tool:     "create_refund",
			summary:  "超限额人工审批",
			raw:      `{not-valid-json`,
			contains: []string{"已为您完成处理（超限额人工审批）"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatApprovalExecutionReply(tc.tool, tc.summary, []byte(tc.raw))
			if strings.ContainsAny(got, `{}"`) {
				t.Fatalf("reply leaked raw JSON syntax: %q", got)
			}
			for _, want := range tc.contains {
				if !strings.Contains(got, want) {
					t.Fatalf("reply %q missing %q", got, want)
				}
			}
		})
	}
}
