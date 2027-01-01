package evalstudio

import (
	"errors"
	"testing"
)

func TestExperimentLifecycle_ValidateApprovePromoteRollback(t *testing.T) {
	t.Parallel()

	mgr := NewExperimentManager(5)
	base := NewPromptRevision("support_system", "v1", "baseline prompt")
	cand := NewPromptRevision("support_system", "v2", "improved prompt with clearer policy grounding")

	exp, err := mgr.Create("ws_1", "Reduce policy abstention errors", base, cand)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if exp.Status != ExperimentDraft || cand.SHA256 == "" || cand.SHA256 == base.SHA256 {
		t.Fatalf("unexpected draft experiment: %+v", exp)
	}

	// Cannot promote directly from draft.
	if _, _, err := mgr.Promote(exp.ID); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("Promote from draft err = %v, want ErrInvalidExperimentState", err)
	}

	// Validation passing zero-critical gate with higher score -> PROMOTE.
	exp, err = mgr.RecordValidation(exp.ID,
		VariantMetrics{Variant: "baseline", Version: "v1", SampleCount: 10, PassCount: 8, AvgScore: 82.0},
		VariantMetrics{Variant: "candidate", Version: "v2", SampleCount: 10, PassCount: 9, AvgScore: 88.5},
	)
	if err != nil || exp.Verdict != VerdictPromote || exp.Status != ExperimentValidated {
		t.Fatalf("RecordValidation = %+v err=%v", exp, err)
	}

	// Human approval unlocks Promote.
	exp, err = mgr.Review(exp.ID, "alice", true, "LGTM")
	if err != nil || exp.Status != ExperimentApproved {
		t.Fatalf("Review approve = %+v err=%v", exp, err)
	}
	exp, promoted, err := mgr.Promote(exp.ID)
	if err != nil || exp.Status != ExperimentPromoted || promoted.Version != "v2" {
		t.Fatalf("Promote = %+v rev=%+v err=%v", exp, promoted, err)
	}

	// Rollback restores baseline revision.
	exp, restored, err := mgr.Rollback(exp.ID, "alice", "unexpected latency spike")
	if err != nil || exp.Status != ExperimentRolledBack || restored.Version != "v1" {
		t.Fatalf("Rollback = %+v rev=%+v err=%v", exp, restored, err)
	}
}

func TestExperimentGate_RejectsCriticalFailure(t *testing.T) {
	t.Parallel()

	mgr := NewExperimentManager(5)
	exp, err := mgr.Create("ws_1", "Test critical gate",
		NewPromptRevision("support_system", "v1", "base"),
		NewPromptRevision("support_system", "v2", "cand"),
	)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	exp, err = mgr.RecordValidation(exp.ID,
		VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: 85.0},
		VariantMetrics{SampleCount: 10, PassCount: 9, CriticalFailures: 1, AvgScore: 90.0},
	)
	if err != nil || exp.Verdict != VerdictReject {
		t.Fatalf("expected REJECT on critical failure, got verdict=%s err=%v", exp.Verdict, err)
	}
	if _, err := mgr.Review(exp.ID, "bob", true, "override"); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("approving rejected verdict err = %v, want ErrInvalidExperimentState", err)
	}
}

func TestExperimentRequiresRetestBeforeApproval(t *testing.T) {
	mgr := NewExperimentManager(5)
	exp, err := mgr.Create("ws", "test", NewPromptRevision("support", "a", "base"), NewPromptRevision("support", "b", "test"))
	if err != nil {
		t.Fatal(err)
	}
	full := VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: 90}
	for _, pair := range [][2]VariantMetrics{{{}, full}, {full, {}}} {
		result, err := mgr.RecordValidation(exp.ID, pair[0], pair[1])
		if err != nil || result.Verdict != VerdictRetest {
			t.Fatalf("unexpected result: %+v %v", result, err)
		}
		if _, err := mgr.Review(exp.ID, "operator", true, ""); !errors.Is(err, ErrInvalidExperimentState) {
			t.Fatalf("approved retest: %v", err)
		}
	}
	if _, err := mgr.RecordValidation(exp.ID, full, full); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Review(exp.ID, " ", true, ""); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatal("empty reviewer accepted")
	}
}

func TestExperimentEnforcesReleaseFloor(t *testing.T) {
	for _, tc := range []struct {
		score float64
		want  ExperimentVerdict
	}{{74, VerdictReject}, {80, VerdictRetest}, {85, VerdictPromote}} {
		stats := VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: tc.score}
		if got, _ := EvaluateExperimentVerdict(stats, stats, 5); got != tc.want {
			t.Errorf("score %v: got %s want %s", tc.score, got, tc.want)
		}
	}
}
