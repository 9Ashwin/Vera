package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type stubUncertainErr struct {
	msg       string
	uncertain bool
}

func (e stubUncertainErr) Error() string            { return e.msg }
func (e stubUncertainErr) IsUncertainOutcome() bool { return e.uncertain }

func TestBuildIdempotencyKey(t *testing.T) {
	convA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	convB := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	key1 := BuildIdempotencyKey(convA, "create_refund", "ORD-10086")
	key2 := BuildIdempotencyKey(convA, "create_refund", "ORD-10086")
	if key1 != key2 {
		t.Fatalf("expected deterministic key, got %q vs %q", key1, key2)
	}

	parts := strings.Split(key1, ":")
	if len(parts) != 3 || parts[0] != "create_refund" || parts[1] != "ORD-10086" || len(parts[2]) != 16 {
		t.Fatalf("unexpected idempotency key format: %q", key1)
	}

	diffConv := BuildIdempotencyKey(convB, "create_refund", "ORD-10086")
	diffTool := BuildIdempotencyKey(convA, "create_return", "ORD-10086")
	diffTarget := BuildIdempotencyKey(convA, "create_refund", "ORD-10087")

	for label, other := range map[string]string{
		"conversation": diffConv,
		"tool":         diffTool,
		"target":       diffTarget,
	} {
		if other == key1 {
			t.Errorf("expected distinct key when %s differs, got collision %q", label, other)
		}
	}

	seen := make(map[string]struct{}, 100)
	for range 100 {
		k := BuildIdempotencyKey(uuid.New(), "create_refund", "ORD-10086")
		if _, dup := seen[k]; dup {
			t.Fatalf("unexpected collision across random conversations: %q", k)
		}
		seen[k] = struct{}{}
	}
}

func TestApprovalConstantsAndThreshold(t *testing.T) {
	if AutonomousRefundLimitCNY != 500.0 {
		t.Fatalf("AutonomousRefundLimitCNY = %v, want 500.0", AutonomousRefundLimitCNY)
	}
	if KindConfirmation != "confirmation" || KindApproval != "approval" {
		t.Fatalf("unexpected approval kinds: %q / %q", KindConfirmation, KindApproval)
	}

	classify := func(amount float64) ApprovalKind {
		if amount > AutonomousRefundLimitCNY {
			return KindApproval
		}
		return KindConfirmation
	}
	if got := classify(199.0); got != KindConfirmation {
		t.Errorf("199.0 -> %q, want %q", got, KindConfirmation)
	}
	if got := classify(500.0); got != KindConfirmation {
		t.Errorf("500.0 boundary -> %q, want %q", got, KindConfirmation)
	}
	if got := classify(500.01); got != KindApproval {
		t.Errorf("500.01 -> %q, want %q", got, KindApproval)
	}
}

func TestUncertainErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"direct uncertain", stubUncertainErr{msg: "timeout after commit", uncertain: true}, true},
		{"wrapped uncertain", fmt.Errorf("commerce call: %w", stubUncertainErr{msg: "504", uncertain: true}), true},
		{"explicit non-uncertain", stubUncertainErr{msg: "validation failed", uncertain: false}, false},
		{"plain error", errors.New("connection refused"), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ue, ok := errors.AsType[UncertainError](tc.err)
			got := ok && ue.IsUncertainOutcome()
			if got != tc.want {
				t.Fatalf("uncertain=%v, want %v for %v", got, tc.want, tc.err)
			}
		})
	}

	wrapped := fmt.Errorf("%w (idempotency_key=k1)", ErrUncertainExecution)
	if !errors.Is(wrapped, ErrUncertainExecution) {
		t.Fatalf("expected wrapped ErrUncertainExecution to match via errors.Is")
	}
}

func TestDecisionOutcomeJSON(t *testing.T) {
	normal := DecisionOutcome{
		ExecutionResult: json.RawMessage(`{"refund_id":"RF-1"}`),
	}
	b, err := json.Marshal(normal)
	if err != nil {
		t.Fatalf("marshal normal outcome: %v", err)
	}
	if strings.Contains(string(b), `"uncertain"`) {
		t.Fatalf("expected uncertain=false to be omitted, got %s", b)
	}
	if !strings.Contains(string(b), `"RF-1"`) {
		t.Fatalf("expected execution_result in JSON, got %s", b)
	}

	uncertain := DecisionOutcome{
		Uncertain:    true,
		ErrorMessage: ErrUncertainExecution.Error(),
	}
	ub, err := json.Marshal(uncertain)
	if err != nil {
		t.Fatalf("marshal uncertain outcome: %v", err)
	}
	if !strings.Contains(string(ub), `"uncertain":true`) {
		t.Fatalf("expected uncertain=true in JSON, got %s", ub)
	}
}
