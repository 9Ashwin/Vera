package evalstudio

import (
	"fmt"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

func TestStripBlindAuditLabels(t *testing.T) {
	raw := "model_name=deepseek-v4.1-flash model_slot=primary [flagged] gpt-5.1 channel=feishu: user asked refund"
	clean := StripBlindAuditLabels(raw)
	for _, banned := range []string{"deepseek-v4.1-flash", "primary", "[flagged]", "gpt-5.1", "feishu"} {
		if strings.Contains(clean, banned) {
			t.Fatalf("expected blind label %q stripped, got %q", banned, clean)
		}
	}
}

func TestDeduplicateMicroScenariosAndTruncateAtFirstError(t *testing.T) {
	var cases []sqlc.EvalCaseResult
	for i := 0; i < 6; i++ {
		cases = append(cases, sqlc.EvalCaseResult{
			CaseKey:        fmt.Sprintf("handoff-%d", i),
			Category:       "approval_boundary",
			FailureReasons: []string{"未调用预期工具 escalate_to_human"},
		})
	}
	for i := 0; i < 7; i++ {
		cases = append(cases, sqlc.EvalCaseResult{
			CaseKey:        fmt.Sprintf("rag-%d", i),
			Category:       "policy_rag",
			FailureReasons: []string{"政策问答未附带官方知识库引用"},
		})
	}
	cases = append(cases, sqlc.EvalCaseResult{
		CaseKey:        "compound-1",
		Category:       "approval_boundary",
		FailureReasons: []string{"未调用预期工具 query_order", "违规调用禁止工具 create_refund"},
	})

	deduped := DeduplicateMicroScenarios(cases)
	// Expected: 2 handoff + 5 policy + 1 compound = 8.
	if len(deduped) != 8 {
		t.Fatalf("expected 8 deduplicated scenarios (2 handoff + 5 policy + 1 compound), got %d", len(deduped))
	}

	turns := []TrajectoryTurn{
		{TurnIndex: 1, User: "hi", Assistant: "hello"},
		{TurnIndex: 2, User: "where is order", Assistant: "arriving tomorrow", Failed: true, FailReason: "fabricated ETA"},
		{TurnIndex: 3, User: "really?", Assistant: "actually delayed in sorting hub"},
	}
	prefix, firstIdx := TruncateAtFirstError(turns)
	if firstIdx != 1 || len(prefix) != 2 {
		t.Fatalf("expected first error truncation at idx=1 (len=2), got idx=%d len=%d", firstIdx, len(prefix))
	}
}

func TestSelectThreeBucketAuditCandidates(t *testing.T) {
	cands := []QAAuditCandidate{
		{ConversationID: "low-1", OverallScore: 52, RiskFlags: []string{"unauthorized_commitment"}},
		{ConversationID: "low-2", OverallScore: 68, RiskFlags: []string{"unfulfilled_refund_promise"}},
		{ConversationID: "low-3", OverallScore: 71},
		{ConversationID: "mid-1", OverallScore: 76},
		{ConversationID: "mid-2", OverallScore: 82},
		{ConversationID: "mid-3", OverallScore: 88},
		{ConversationID: "hi-1", OverallScore: 95},
		{ConversationID: "hi-2", OverallScore: 96},
		{ConversationID: "hi-3", OverallScore: 99},
	}
	picked := SelectThreeBucketAuditCandidates(cands, 6, 42)
	if len(picked) != 6 {
		t.Fatalf("expected 6 candidates, got %d", len(picked))
	}
	var gotLow, gotMid, gotHigh int
	for _, p := range picked {
		switch {
		case p.OverallScore < 75 || len(p.RiskFlags) > 0:
			gotLow++
		case p.OverallScore <= 88:
			gotMid++
		default:
			gotHigh++
		}
	}
	if gotLow < 2 || gotMid < 2 || gotHigh < 2 {
		t.Fatalf("expected balanced 3-bucket allocation (>=2 each), got low=%d mid=%d high=%d", gotLow, gotMid, gotHigh)
	}
}
