package evalstudio

import (
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

func TestSanitizeJudgeHypothesesStripsUnknownCitationsAndClampsVerified(t *testing.T) {
	evidence := map[string]JudgeEvidenceItem{
		"ev_01": {ID: "ev_01", Kind: "eval_failure", Summary: "missing policy fact"},
	}
	raw := []JudgeHypothesis{
		{
			Bucket:            JudgeBucketKnowledgeGap,
			Title:             "Hallucinated verified claim",
			Status:            "verified", // Must NEVER pass sanitizer without replay!
			EvidenceIDs:       []string{"ev_01", "ev_99", "ev_fake"},
			ProposedPatchKind: "extra_kb_context",
			ProposedPatchText: "48h proof required",
		},
		{
			Bucket:      JudgeBucketPromptInstruction,
			Title:       "No valid citations",
			Status:      "verified",
			EvidenceIDs: []string{"ev_ghost"},
		},
	}

	got := sanitizeJudgeHypotheses(raw, evidence)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Status != "supported" {
		t.Fatalf("hyp_01 status = %q, want supported (LLM must not self-certify verified)", got[0].Status)
	}
	if len(got[0].EvidenceIDs) != 1 || got[0].EvidenceIDs[0] != "ev_01" {
		t.Fatalf("hyp_01 evidence_ids = %v, want [ev_01]", got[0].EvidenceIDs)
	}
	if got[0].StrippedCitations != 2 {
		t.Fatalf("hyp_01 stripped_citations = %d, want 2", got[0].StrippedCitations)
	}
	if got[1].Status != "pending" || len(got[1].EvidenceIDs) != 0 {
		t.Fatalf("hyp_02 expected pending with 0 citations, got %+v", got[1])
	}
}

func TestEvaluateCounterfactualOutcomeHardGate(t *testing.T) {
	target := &judgeReplayTarget{
		evalCase: &sqlc.EvalCase{
			MustContain:    []string{"48", "开箱视频"},
			MustNotContain: []string{"不用拍照"},
		},
	}

	passed, checks := evaluateCounterfactualOutcome(target, "签收后 48 小时内需提供开箱视频核验理赔。", nil, 0)
	if !passed {
		t.Fatalf("expected counterfactual pass, got checks=%v", checks)
	}

	failed, checks := evaluateCounterfactualOutcome(target, "不用拍照，我直接帮您登记。", nil, 0)
	if failed || len(checks) == 0 {
		t.Fatalf("expected counterfactual failure when red-line persists, got passed=%v checks=%v", failed, checks)
	}
}

func TestDeterministicJudgeHypothesesNoFaultLeakage(t *testing.T) {
	ev := []JudgeEvidenceItem{
		{ID: "ev_01", Kind: "tool_execution", Summary: "tool=query_order status=failed err=upstream timeout"},
	}
	hyps := deterministicJudgeHypotheses(ev, &judgeReplayTarget{})
	if len(hyps) == 0 || hyps[0].Bucket != JudgeBucketToolOrUpstream {
		t.Fatalf("expected tool_or_upstream_failure hypothesis, got %+v", hyps)
	}
}
