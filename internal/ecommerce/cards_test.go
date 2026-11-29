package ecommerce

import (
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
}
