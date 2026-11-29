package opspro

import "testing"

func TestAnalyzeVisitorTurn(t *testing.T) {
	t.Run("complaint scores emotion 1", func(t *testing.T) {
		emo, sat, intent, _ := AnalyzeVisitorTurn("太差了，我要去 12315 投诉你们！")
		if emo != 1 || sat != 1 || intent != "complaint" {
			t.Fatalf("expected (1, 1, complaint), got (%d, %d, %q)", emo, sat, intent)
		}
	})

	t.Run("damaged parcel refund scores emotion 2 and refund intent", func(t *testing.T) {
		emo, sat, intent, _ := AnalyzeVisitorTurn("商品破损了我要申请退款")
		if emo != 2 || sat != 2 || intent != "refund" {
			t.Fatalf("expected (2, 2, refund), got (%d, %d, %q)", emo, sat, intent)
		}
	})

	t.Run("positive feedback scores emotion 5", func(t *testing.T) {
		emo, sat, _, _ := AnalyzeVisitorTurn("谢谢你，已经解决了非常满意！")
		if emo != 5 || sat != 5 {
			t.Fatalf("expected (5, 5), got (%d, %d)", emo, sat)
		}
	})

	t.Run("invoice inquiry stays neutral", func(t *testing.T) {
		emo, sat, intent, _ := AnalyzeVisitorTurn("请问如何补开增值税电子发票？")
		if emo != 3 || sat != 3 || intent != "invoice" {
			t.Fatalf("expected (3, 3, invoice), got (%d, %d, %q)", emo, sat, intent)
		}
	})
}
