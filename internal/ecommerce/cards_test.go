package ecommerce

import (
	"encoding/json"
	"testing"
)

func TestLogisticsTimelineAndAfterSalesCards(t *testing.T) {
	t.Run("anomaly logistics builds warning checkpoint and actions", func(t *testing.T) {
		ord := Order{
			OrderID:      "ORD-20001",
			ItemName:     "客制化机械键盘 75%",
			AmountCNY:    299,
			Status:       "in_transit",
			Carrier:      "顺丰速运",
			TrackingNo:   "SF200010003",
			ShippingNote: "杭州分拣中心滞留48小时，预计延迟派送",
		}
		card := LogisticsTimelineCardPayload(ord, map[string]any{
			"carrier":       ord.Carrier,
			"tracking_no":   ord.TrackingNo,
			"shipping_note": ord.ShippingNote,
		})
		if card["type"] != "logistics_timeline" {
			t.Fatalf("expected type logistics_timeline, got %v", card["type"])
		}
		if anomaly, _ := card["anomaly"].(bool); !anomaly {
			t.Fatalf("expected anomaly=true for delayed parcel")
		}
		cps, _ := card["checkpoints"].([]LogisticsCheckpoint)
		if len(cps) < 2 || cps[len(cps)-1].State != "warning" {
			t.Fatalf("expected warning checkpoint, got %+v", cps)
		}
		acts, _ := card["actions"].([]CardAction)
		if len(acts) < 2 {
			t.Fatalf("expected action buttons, got %+v", acts)
		}
	})

	t.Run("after sales options adapts badge for high-value orders", func(t *testing.T) {
		highVal := Order{OrderID: "ORD-10087", ItemName: "旗舰智能手表 Ultra", AmountCNY: 1299}
		card := AfterSalesOptionsCardPayload(highVal, "", "", nil)
		if card["type"] != "after_sales_options" {
			t.Fatalf("expected type after_sales_options, got %v", card["type"])
		}
		opts, _ := card["options"].([]AfterSalesOption)
		if len(opts) != 3 || opts[0].Badge != "专员加急审批" {
			t.Fatalf("expected 3 options with specialist approval badge for >500 CNY, got %+v", opts)
		}
	})

	t.Run("after sales options normalizes custom labels and prompts", func(t *testing.T) {
		ord := Order{OrderID: "ORD-10086", ItemName: "无线降噪耳机", AmountCNY: 199}
		card := AfterSalesOptionsCardPayload(ord, "", "", []AfterSalesOption{{Label: "极速退款"}})
		opts, _ := card["options"].([]AfterSalesOption)
		if len(opts) != 1 || opts[0].ID != "opt-1" || opts[0].ActionURI != "action://prompt/opt-1" || opts[0].Prompt == "" {
			t.Fatalf("expected normalized custom option defaults, got %+v", opts)
		}
	})
}

func TestAfterSalesOptionListUnmarshalJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		raw       string
		wantCount int
		wantLabel string
	}{
		{
			name:      "standard object array",
			raw:       `[{"id":"r1","label":"退货退款","description":"desc","prompt":"退货"}]`,
			wantCount: 1,
			wantLabel: "退货退款",
		},
		{
			name:      "stringified json array",
			raw:       `"[{\"label\":\"退货退款\",\"prompt\":\"退货\"}]"`,
			wantCount: 1,
			wantLabel: "退货退款",
		},
		{
			name:      "double encoded json array string",
			raw:       `"[{\"label\":\"极速换货\",\"prompt\":\"换货\"}]"`,
			wantCount: 1,
			wantLabel: "极速换货",
		},
		{
			name:      "single json object",
			raw:       `{"label":"退货退款","prompt":"退货"}`,
			wantCount: 1,
			wantLabel: "退货退款",
		},
		{
			name:      "array of plain strings",
			raw:       `["退货退款", "仅退款"]`,
			wantCount: 2,
			wantLabel: "退货退款",
		},
		{
			name:      "plain prose string falls back to nil",
			raw:       `"return_refund, refund_only"`,
			wantCount: 0,
		},
		{
			name:      "empty string falls back to nil",
			raw:       `""`,
			wantCount: 0,
		},
		{
			name:      "null falls back to nil",
			raw:       `null`,
			wantCount: 0,
		},
	}

	// Test genuine double-encoded JSON string explicitly (depth 2).
	doubleEncodedBytes, err := json.Marshal(`[{"label":"极速换货","prompt":"换货"}]`)
	if err != nil {
		t.Fatalf("marshal inner json string: %v", err)
	}
	doubleEncodedOuter, err := json.Marshal(string(doubleEncodedBytes))
	if err != nil {
		t.Fatalf("marshal double-encoded json string: %v", err)
	}
	cases[2].raw = string(doubleEncodedOuter)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var opts AfterSalesOptionList
			if err := json.Unmarshal([]byte(tc.raw), &opts); err != nil {
				t.Fatalf("Unmarshal(%s): %v", tc.raw, err)
			}
			if len(opts) != tc.wantCount {
				t.Fatalf("len(opts) = %d, want %d (%+v)", len(opts), tc.wantCount, opts)
			}
			if tc.wantCount > 0 && opts[0].Label != tc.wantLabel {
				t.Fatalf("opts[0].Label = %q, want %q", opts[0].Label, tc.wantLabel)
			}
		})
	}
}
