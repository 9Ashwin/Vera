package assistant

import (
	"strings"
	"testing"
)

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
