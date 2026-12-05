package assistant

import "testing"

func TestComputeRewriteDiff(t *testing.T) {
	exact := ComputeRewriteDiff("d1", "您好，订单 ORD-10086 已签收。", "  您好，订单 ORD-10086 已签收。 ")
	if exact.Action != "adopted_exact" || exact.EditRatio != 0.0 || exact.DraftID != "d1" {
		t.Fatalf("expected adopted_exact with 0.0 edit ratio, got %+v", exact)
	}

	edited := ComputeRewriteDiff("d2", "您好，请提供订单号为您核实。", "您好，请提供订单号和面单照片为您核实。")
	if edited.Action != "edited" || edited.EditRatio <= 0.0 || edited.EditRatio >= 0.85 {
		t.Fatalf("expected edited action with moderate ratio, got %+v", edited)
	}

	ignored := ComputeRewriteDiff("d3", "短模板答复", "完全改写了另一种完全不相干的长回复流程说明与转人工指引。")
	if ignored.Action != "ignored" || ignored.EditRatio < 0.85 {
		t.Fatalf("expected ignored action when heavily rewritten, got %+v", ignored)
	}
}
