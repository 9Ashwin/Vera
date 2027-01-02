package evalstudio

import (
	"testing"

	"github.com/google/uuid"
)

func TestPickDeterministicABVariantIsStickyAndBalanced(t *testing.T) {
	expID := "exp_online_ab_test"
	convID := uuid.New()
	first := pickDeterministicABVariant(expID, convID, "")
	for range 10 {
		if got := pickDeterministicABVariant(expID, convID, ""); got != first {
			t.Fatalf("variant drifted for same conversation: got %q, want %q", got, first)
		}
	}
	if got := pickDeterministicABVariant(expID, convID, "b"); got != "B" {
		t.Fatalf("explicit hint 'b' returned %q, want B", got)
	}
	if got := pickDeterministicABVariant(expID, convID, "A"); got != "A" {
		t.Fatalf("explicit hint 'A' returned %q, want A", got)
	}
}

func TestRecommendOnlineABVariantGate(t *testing.T) {
	inc, _ := recommendOnlineABVariant(
		OnlineABVariantStats{Variant: "A", Conversations: 2},
		OnlineABVariantStats{Variant: "B", Conversations: 5},
	)
	if inc != "inconclusive" {
		t.Fatalf("expected inconclusive under minimum sample size, got %q", inc)
	}

	pickA, _ := recommendOnlineABVariant(
		OnlineABVariantStats{Variant: "A", Conversations: 10, HandoffRate: 10, AvgQAScore: 85},
		OnlineABVariantStats{Variant: "B", Conversations: 10, HandoffRate: 30, AvgQAScore: 84},
	)
	if pickA != "A" {
		t.Fatalf("expected A when B handoff rate spikes, got %q", pickA)
	}

	pickB, _ := recommendOnlineABVariant(
		OnlineABVariantStats{Variant: "A", Conversations: 10, HandoffRate: 15, AvgQAScore: 82, ThumbsDown: 2},
		OnlineABVariantStats{Variant: "B", Conversations: 10, HandoffRate: 10, AvgQAScore: 88, ThumbsDown: 0},
	)
	if pickB != "B" {
		t.Fatalf("expected B when B improves QA and handoff rate, got %q", pickB)
	}
}

func TestExperimentManagerStartStopOnlineAB(t *testing.T) {
	mgr := NewExperimentManager(1)
	wsID := uuid.NewString()
	exp, err := mgr.Create(wsID, "Improve invoice accuracy",
		NewPromptRevision("support_prompt", "base", "baseline prompt"),
		NewPromptRevision("support_prompt", "cand", "candidate prompt"),
	)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := mgr.RecordValidation(exp.ID,
		VariantMetrics{SampleCount: 5, PassCount: 4, AvgScore: 80},
		VariantMetrics{SampleCount: 5, PassCount: 5, AvgScore: 90},
	); err != nil {
		t.Fatalf("validate: %v", err)
	}
	started, err := mgr.StartOnlineAB(exp.ID)
	if err != nil || started.Status != ExperimentRunningAB {
		t.Fatalf("start online ab failed: status=%v err=%v", started.Status, err)
	}
	stopped, err := mgr.StopOnlineAB(exp.ID)
	if err != nil || stopped.Status != ExperimentValidated {
		t.Fatalf("stop online ab failed: status=%v err=%v", stopped.Status, err)
	}
}
