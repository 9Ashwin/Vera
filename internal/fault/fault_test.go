package fault

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRegistry_EnvironmentGateFailsClosed(t *testing.T) {
	t.Parallel()

	prod := NewRegistry("production", []string{"dev", "test", "eval"})
	if prod.Settings().EnvironmentAllowed {
		t.Fatal("expected production environment to disallow fault injection")
	}
	if _, err := prod.UpdateRule(FaultCommerceTimeout, UpdateRuleRequest{Enabled: new(true)}); !errors.Is(err, ErrEnvironmentForbidden) {
		t.Fatalf("UpdateRule in prod err = %v, want ErrEnvironmentForbidden", err)
	}
	if err := prod.ApplyCommerceFault(t.Context(), "create_refund"); err != nil {
		t.Fatalf("ApplyCommerceFault in prod = %v, want nil", err)
	}
}

func TestRegistry_CommerceFaultsAndAudit(t *testing.T) {
	t.Parallel()

	reg := NewRegistry("test", []string{"dev", "test"})

	// Target-scoped uncertain fault only triggers on matching target.
	if _, err := reg.UpdateRule(FaultCommerceUncertain, UpdateRuleRequest{
		Enabled: new(true),
		Target:  new("create_refund"),
	}); err != nil {
		t.Fatalf("UpdateRule failed: %v", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); err != nil {
		t.Fatalf("non-matching target got err = %v, want nil", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "create_refund"); !errors.Is(err, ErrInjectedUncertain) {
		t.Fatalf("matching target err = %v, want ErrInjectedUncertain", err)
	}

	// Reset restores disabled state.
	if _, err := reg.ResetRule(FaultCommerceUncertain); err != nil {
		t.Fatalf("ResetRule failed: %v", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "create_refund"); err != nil {
		t.Fatalf("after reset err = %v, want nil", err)
	}

	// Timeout fault respects minimal delay and returns DeadlineExceeded.
	if _, err := reg.UpdateRule(FaultCommerceTimeout, UpdateRuleRequest{
		Enabled: new(true),
		Delay:   new(time.Millisecond),
	}); err != nil {
		t.Fatalf("UpdateRule timeout failed: %v", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout fault err = %v, want context.DeadlineExceeded", err)
	}

	execs := reg.ListExecutions("", 10)
	if len(execs) != 2 || execs[0].FaultType != FaultCommerceTimeout || execs[1].FaultType != FaultCommerceUncertain {
		t.Fatalf("unexpected audit executions: %+v", execs)
	}
}

func TestApplyRAGTruncation(t *testing.T) {
	t.Parallel()

	reg := NewRegistry("eval", []string{"eval"})
	chunks := []string{"chunk-1", "chunk-2", "chunk-3"}

	// Disabled by default.
	got, applied := ApplyRAGTruncation(reg, "policy_search", chunks)
	if applied || len(got) != 3 {
		t.Fatalf("disabled truncation returned applied=%v len=%d", applied, len(got))
	}

	if _, err := reg.UpdateRule(FaultRAGContextTruncation, UpdateRuleRequest{
		Enabled: new(true),
		TopK:    new(2),
	}); err != nil {
		t.Fatalf("UpdateRule failed: %v", err)
	}

	got, applied = ApplyRAGTruncation(reg, "policy_search", chunks)
	if !applied || len(got) != 2 || got[0] != "chunk-1" || got[1] != "chunk-2" {
		t.Fatalf("unexpected truncated chunks: applied=%v got=%v", applied, got)
	}
}
