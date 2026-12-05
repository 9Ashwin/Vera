package assistant

import (
	"strings"
	"testing"
)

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

func TestBuildDeterministicSessionSummary(t *testing.T) {
	t.Parallel()

	s := buildDeterministicSessionSummary(
		AssistInput{
			BuyerExternalID: "buyer-alice",
			Transcript:      []string{"[visitor] 订单 ORD-10086 怎么申请退款？", "[assistant] 请问您要申请仅退款还是退货退款？"},
			OrderSummaries:  []string{"ORD-10086 | 无线降噪耳机 | ¥199.00 | 状态:delivered"},
			Citations:       []AssistCitation{{DocID: "d1", Title: "7天无理由退货规则", Excerpt: "签收7日内支持退货"}},
		},
		"退款规则咨询",
		"您好，已为您核对政策。",
	)
	if s == nil {
		t.Fatal("expected non-nil structured summary")
	}
	if !strings.Contains(s.Background, "ORD-10086") {
		t.Fatalf("expected order ID in background, got %q", s.Background)
	}
	if !strings.Contains(s.CustomerIssue, "申请退款") {
		t.Fatalf("expected latest visitor issue, got %q", s.CustomerIssue)
	}
	if !strings.Contains(s.Progress, "7天无理由退货规则") {
		t.Fatalf("expected citation title in progress, got %q", s.Progress)
	}
	if s.Resolution == "" {
		t.Fatal("expected non-empty resolution")
	}
}
