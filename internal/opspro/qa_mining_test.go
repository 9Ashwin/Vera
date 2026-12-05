package opspro

import (
	"context"
	"strings"
	"testing"
)

func TestStripBlindProvenance(t *testing.T) {
	t.Parallel()

	raw := "model_name=deepseek-v4.1-flash channel=wecom [flagged] 你好，订单已签收。"
	got := stripBlindProvenance(raw)
	for _, leak := range []string{"deepseek-v4.1-flash", "wecom", "[flagged]"} {
		if strings.Contains(got, leak) {
			t.Fatalf("expected provenance token %q stripped, got %q", leak, got)
		}
	}
	if !strings.Contains(got, "你好，订单已签收。") {
		t.Fatalf("expected conversation content preserved, got %q", got)
	}
}

func TestSelectCARESampledReports_ThreeBucketAllocation(t *testing.T) {
	t.Parallel()

	reports := []QAReport{
		{ID: "h1", ConversationID: "c1", OverallScore: 55, RiskFlags: []string{"tool_fact_contradiction"}, PromiseFulfilled: true},
		{ID: "h2", ConversationID: "c2", OverallScore: 68, RiskFlags: []string{"backend_token_leak"}, PromiseFulfilled: true},
		{ID: "h3", ConversationID: "c3", OverallScore: 90, RiskFlags: nil, PromiseFulfilled: false},
		{ID: "b1", ConversationID: "c4", OverallScore: 78, RiskFlags: nil, PromiseFulfilled: true},
		{ID: "b2", ConversationID: "c5", OverallScore: 84, RiskFlags: nil, PromiseFulfilled: true},
		{ID: "p1", ConversationID: "c6", OverallScore: 95, RiskFlags: nil, PromiseFulfilled: true},
		{ID: "p2", ConversationID: "c7", OverallScore: 98, RiskFlags: nil, PromiseFulfilled: true},
	}

	picked := SelectCARESampledReports(reports, 6, 42)
	if len(picked) != 6 {
		t.Fatalf("expected 6 CARE sampled reports, got %d", len(picked))
	}
	var high, mid, pass int
	seen := make(map[string]bool)
	for _, r := range picked {
		if seen[r.ID] {
			t.Fatalf("duplicate report sampled: %s", r.ID)
		}
		seen[r.ID] = true
		switch {
		case r.OverallScore < 75 || len(r.RiskFlags) > 0 || !r.PromiseFulfilled:
			high++
		case r.OverallScore <= 88:
			mid++
		default:
			pass++
		}
	}
	if high != 2 || mid != 2 || pass != 2 {
		t.Fatalf("expected balanced 2/2/2 CARE allocation, got high=%d borderline=%d passing=%d", high, mid, pass)
	}
	if picked[0].ID != "h1" {
		t.Fatalf("expected lowest-score high-risk item h1 first, got %s", picked[0].ID)
	}
}

func TestBlindAuditorCallbackWiring(t *testing.T) {
	t.Parallel()

	var svc Service
	called := false
	svc.SetBlindAuditor(func(_ context.Context, in BlindAuditInput) (BlindAuditVerdict, bool) {
		called = true
		if len(in.ToolSteps) != 1 || in.ToolSteps[0].Name != "query_order" {
			t.Fatalf("unexpected tool steps passed to auditor: %+v", in.ToolSteps)
		}
		return BlindAuditVerdict{RiskFlags: []string{"tool_fact_contradiction"}, PolicyPenalty: 10}, true
	})
	if svc.blindAuditor == nil {
		t.Fatal("expected blindAuditor to be set")
	}
	v, ok := svc.blindAuditor(context.Background(), BlindAuditInput{
		ToolSteps: []BlindToolStep{{Name: "query_order", Target: "ORD-10086"}},
	})
	if !called || !ok || len(v.RiskFlags) != 1 || v.RiskFlags[0] != "tool_fact_contradiction" {
		t.Fatalf("unexpected blindAuditor result: ok=%v verdict=%+v", ok, v)
	}
}
