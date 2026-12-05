package evalstudio

import (
	"math"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

func TestComputeSessionABDelta(t *testing.T) {
	t.Parallel()

	control := []SessionMetricSample{
		{SessionID: "c1", Numerator: 1, Denominator: 3},
		{SessionID: "c2", Numerator: 1, Denominator: 3},
		{SessionID: "c3", Numerator: 0, Denominator: 2},
		{SessionID: "c4", Numerator: 1, Denominator: 2},
	}
	treatment := []SessionMetricSample{
		{SessionID: "t1", Numerator: 3, Denominator: 3},
		{SessionID: "t2", Numerator: 3, Denominator: 3},
		{SessionID: "t3", Numerator: 2, Denominator: 2},
		{SessionID: "t4", Numerator: 2, Denominator: 2},
	}

	rep := ComputeSessionABDelta(control, treatment)
	if math.Abs(rep.ControlRate-0.30) > 1e-6 || math.Abs(rep.TreatmentRate-1.0) > 1e-6 {
		t.Fatalf("unexpected rates: %+v", rep)
	}
	if !rep.StatisticallySignificant || rep.Direction != "positive" {
		t.Fatalf("expected positive statistically significant lift, got %+v", rep)
	}
	if rep.CI95Low <= 0 || rep.CI95High < rep.CI95Low {
		t.Fatalf("expected positive CI95 bounds, got [%f, %f]", rep.CI95Low, rep.CI95High)
	}

	empty := ComputeSessionABDelta(nil, nil)
	if empty.StatisticallySignificant || empty.Direction != "neutral" {
		t.Fatalf("expected neutral empty report, got %+v", empty)
	}
}

func TestEvaluateMemoryEvidenceAttribution(t *testing.T) {
	t.Parallel()

	memories := []MemoryEvidenceItem{
		{MemoryID: "m1", Statement: "Prefers SF Express", SourceTurnID: "turn-1", QuotedEvidence: "please use SF Express"},
		{MemoryID: "m2", Statement: "Has VIP badge", SourceTurnID: "", QuotedEvidence: "VIP"},
		{MemoryID: "m3", Statement: "Wants refund anyway", SourceTurnID: "turn-2", QuotedEvidence: "guaranteed instant refund"},
	}
	sources := []string{"Visitor msg: Please use   SF Express next time."}

	rep := EvaluateMemoryEvidenceAttribution(memories, sources)
	if rep.TotalMemories != 3 || rep.AttributedMemories != 1 {
		t.Fatalf("expected 1/3 attributed memories, got %+v", rep)
	}
	if len(rep.UngroundedMemories) != 2 || rep.UngroundedMemories[0] != "m2" || rep.UngroundedMemories[1] != "m3" {
		t.Fatalf("unexpected ungrounded list: %+v", rep.UngroundedMemories)
	}
	if math.Abs(rep.EvidenceAttributionRate-(1.0/3.0)) > 1e-6 {
		t.Fatalf("unexpected attribution rate: %v", rep.EvidenceAttributionRate)
	}
}

func TestComputeWOWServiceMetrics(t *testing.T) {
	t.Parallel()

	turns := []ServiceTurnSample{
		{ResolvedFirstContact: true, Escalated: false, GroundingViolations: 0, ResponseChars: 100, ToolCalls: 1, LatencyMs: 1200},
		{ResolvedFirstContact: false, Escalated: true, GroundingViolations: 1, ResponseChars: 200, ToolCalls: 3, LatencyMs: 2400},
	}
	kpi := ComputeWOWServiceMetrics(turns)
	if kpi.TotalTurns != 2 || kpi.FirstContactResolutionRate != 0.5 || kpi.HandoffRate != 0.5 || kpi.GroundingViolationRate != 0.5 {
		t.Fatalf("unexpected KPI rates: %+v", kpi)
	}
	if kpi.AvgResponseChars != 150 || kpi.AvgToolCalls != 2 || kpi.AvgLatencyMs != 1800 {
		t.Fatalf("unexpected KPI averages: %+v", kpi)
	}
}

func TestBuildCompareAnalytics(t *testing.T) {
	t.Parallel()

	runA := []sqlc.EvalCaseResult{
		{CaseKey: "c1", Passed: false, FailureReasons: []string{"工具事实冲突：金额不一致"}, ActualResponse: "太长了的回复测试文本", ToolsCalled: []string{"query_order", "query_shipping"}, LatencyMs: 12000},
		{CaseKey: "c2", Passed: false, ActualResponse: "已转接", ToolsCalled: []string{"escalate_to_human"}, LatencyMs: 10000},
	}
	runB := []sqlc.EvalCaseResult{
		{CaseKey: "c1", Passed: true, ActualResponse: "短回复", ToolsCalled: []string{"query_order"}, LatencyMs: 5000},
		{CaseKey: "c2", Passed: true, ActualResponse: "已查到", ToolsCalled: []string{"query_order"}, LatencyMs: 7000},
	}

	ab, wowA, wowB := BuildCompareAnalytics(runA, runB)
	if ab == nil || wowA == nil || wowB == nil {
		t.Fatalf("expected non-nil compare analytics, got ab=%v wowA=%v wowB=%v", ab, wowA, wowB)
	}
	if ab.ControlRate != 0 || ab.TreatmentRate != 1 || ab.AbsoluteLift != 1 {
		t.Fatalf("unexpected A/B lift: %+v", ab)
	}
	if wowA.GroundingViolationRate != 0.5 || wowA.HandoffRate != 0.5 || wowB.FirstContactResolutionRate != 1.0 {
		t.Fatalf("unexpected WOW compare KPIs: A=%+v B=%+v", wowA, wowB)
	}
}
