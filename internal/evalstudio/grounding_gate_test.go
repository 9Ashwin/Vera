package evalstudio

import (
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

func TestEvaluateToolFactGrounding_SplitParcelsAndCompositePay(t *testing.T) {
	traces := []ToolTraceRecord{
		{
			Name: "query_shipping",
			Output: map[string]any{
				"order_id":             "ORD-50001",
				"amount_cny":           528.0,
				"cash_paid_cny":        428.0,
				"coupon_discount_cny":  50.0,
				"balance_deducted_cny": 50.0,
				"tracking_no":          "SF500010001",
				"parcels": []any{
					map[string]any{"tracking_no": "SF500010001", "amount_cny": 299.0},
					map[string]any{"tracking_no": "JD500010002", "amount_cny": 229.0},
				},
			},
		},
	}

	reply := "订单 ORD-50001 拆为两个包裹：SF500010001 与 JD500010002；实付现金 ¥428.00（优惠券 ¥50.00，余额 ¥50.00）。"
	if violations := EvaluateToolFactGrounding(reply, traces); len(violations) != 0 {
		t.Fatalf("expected 0 false-positive violations for split parcels & composite pay, got %v", violations)
	}

	badReply := "订单 ORD-50001 物流单号为 YT999999999。"
	if violations := EvaluateToolFactGrounding(badReply, traces); len(violations) == 0 {
		t.Fatal("expected mismatch violation for fabricated tracking number YT999999999")
	}
}

func TestEvaluateHardGate_PipeAlternativesAndDomainSynonyms(t *testing.T) {
	c := sqlc.EvalCase{
		MustContain: []string{"保价", "税号", "发票", "人工", "7 天|168 小时"},
	}
	resp := "支持价保政策；开具电子普票请提供纳税人识别号，若需特殊处理请转接专席（168 小时内）。"
	out := EvaluateHardGateWithTrace(c, resp, []string{"query_order"}, nil, 1)
	if len(out.FailureReasons) != 0 {
		t.Fatalf("expected domain synonym & pipe matching to pass, got %v", out.FailureReasons)
	}
}
