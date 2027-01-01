package fault

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func newTestRegistry() *Registry {
	return NewRegistry("test", []string{"dev", "test"})
}

func findScenarioStatus(t *testing.T, statuses []ScenarioStatus, id string) ScenarioStatus {
	t.Helper()
	for _, s := range statuses {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("scenario %q not found in %+v", id, statuses)
	return ScenarioStatus{}
}

func TestScenariosListPresets(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	statuses := reg.ListScenarios()
	if len(statuses) != 4 {
		t.Fatalf("ListScenarios len = %d, want 4", len(statuses))
	}
	for _, id := range []string{
		"commerce_timeout_fallback",
		"commerce_uncertain_idempotency",
		"commerce_upstream_5xx",
		"rag_context_truncation",
	} {
		s := findScenarioStatus(t, statuses, id)
		if s.Active {
			t.Errorf("scenario %s active before apply", id)
		}
		if s.StartedAt != nil {
			t.Errorf("scenario %s started_at set before apply", id)
		}
		if len(s.Rules) == 0 || len(s.Checks) == 0 {
			t.Errorf("scenario %s missing rules/checks: %+v", id, s)
		}
		for _, c := range s.Checks {
			if c.Passed || c.ObservedCount != 0 {
				t.Errorf("inactive scenario %s check = %+v, want pending/0", id, c)
			}
		}
	}
}

func TestScenarioApplyListAndChecks(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()

	// Trigger a timeout before applying the scenario: historical executions
	// must not satisfy checks of a later drill run.
	if _, err := reg.UpdateRule(FaultCommerceTimeout, UpdateRuleRequest{Enabled: new(true)}); err != nil {
		t.Fatalf("UpdateRule failed: %v", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pre-apply timeout err = %v, want DeadlineExceeded", err)
	}
	if _, err := reg.ResetRule(FaultCommerceTimeout); err != nil {
		t.Fatalf("ResetRule failed: %v", err)
	}

	applied, err := reg.ApplyScenario("commerce_timeout_fallback")
	if err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	if !applied.Active || applied.StartedAt == nil {
		t.Fatalf("applied scenario not active: %+v", applied)
	}
	if len(applied.Checks) != 1 || applied.Checks[0].Passed || applied.Checks[0].ObservedCount != 0 {
		t.Fatalf("checks after apply = %+v, want pending/0 (history ignored)", applied.Checks)
	}

	if err := reg.ApplyCommerceFault(t.Context(), "create_refund"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("scenario timeout err = %v, want DeadlineExceeded", err)
	}

	listed := findScenarioStatus(t, reg.ListScenarios(), "commerce_timeout_fallback")
	if !listed.Active {
		t.Fatal("scenario should be active after ApplyScenario")
	}
	if len(listed.Checks) != 1 {
		t.Fatalf("checks len = %d, want 1", len(listed.Checks))
	}
	check := listed.Checks[0]
	if !check.Passed || check.ObservedCount != 1 || check.MinCount != 1 || check.FaultType != FaultCommerceTimeout {
		t.Fatalf("check = %+v, want passed with observed=1", check)
	}

	// Second trigger increments the observed count.
	if err := reg.ApplyCommerceFault(t.Context(), "create_refund"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second scenario timeout err = %v, want DeadlineExceeded", err)
	}
	listed = findScenarioStatus(t, reg.ListScenarios(), "commerce_timeout_fallback")
	if listed.Checks[0].ObservedCount != 2 {
		t.Fatalf("observed = %d, want 2", listed.Checks[0].ObservedCount)
	}
}

func TestScenarioApplyDisablesOtherRules(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	if _, err := reg.UpdateRule(FaultRAGContextTruncation, UpdateRuleRequest{Enabled: new(true), TopK: new(1)}); err != nil {
		t.Fatalf("UpdateRule rag failed: %v", err)
	}
	if _, err := reg.ApplyScenario("commerce_upstream_5xx"); err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	if _, applied := ApplyRAGTruncation(reg, "policy_search", []string{"a", "b"}); applied {
		t.Fatal("rag rule should be disabled after applying commerce scenario")
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, ErrInjectedUpstream5xx) {
		t.Fatalf("upstream 5xx err = %v, want ErrInjectedUpstream5xx", err)
	}
	statuses := reg.ListScenarios()
	activeCount := 0
	for _, s := range statuses {
		if s.Active {
			activeCount++
			if s.ID != "commerce_upstream_5xx" {
				t.Errorf("unexpected active scenario %s", s.ID)
			}
		}
	}
	if activeCount != 1 {
		t.Fatalf("active scenario count = %d, want 1", activeCount)
	}
}

func TestScenarioRAGTruncationApplyAndReset(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	applied, err := reg.ApplyScenario("rag_context_truncation")
	if err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	if len(applied.Rules) != 1 || applied.Rules[0].TopK != 1 {
		t.Fatalf("rag scenario rules = %+v, want top_k=1", applied.Rules)
	}
	got, truncated := ApplyRAGTruncation(reg, "policy_search", []string{"c1", "c2", "c3"})
	if !truncated || len(got) != 1 {
		t.Fatalf("truncation applied=%v len=%d, want true/1", truncated, len(got))
	}
	listed := findScenarioStatus(t, reg.ListScenarios(), "rag_context_truncation")
	if !listed.Checks[0].Passed || listed.Checks[0].ObservedCount != 1 {
		t.Fatalf("rag check = %+v, want passed with observed=1", listed.Checks[0])
	}

	reset, err := reg.ResetScenario("rag_context_truncation")
	if err != nil {
		t.Fatalf("ResetScenario failed: %v", err)
	}
	if reset.Active || reset.StartedAt != nil || reset.Checks[0].Passed || reset.Checks[0].ObservedCount != 0 {
		t.Fatalf("reset status = %+v, want inactive/pending", reset)
	}
	if _, truncated := ApplyRAGTruncation(reg, "policy_search", []string{"c1", "c2", "c3"}); truncated {
		t.Fatal("rag truncation still active after ResetScenario")
	}
	if settings := reg.Settings(); len(settings.Rules) != 4 {
		t.Fatalf("rules len = %d, want 4", len(settings.Rules))
	}
	for _, rule := range reg.Settings().Rules {
		if rule.Enabled {
			t.Errorf("rule %s still enabled after scenario reset", rule.FaultType)
		}
	}
}

func TestScenarioResetRuleClearsActiveScenario(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	if _, err := reg.ApplyScenario("commerce_uncertain_idempotency"); err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	// Resetting an unrelated rule keeps the scenario active.
	if _, err := reg.ResetRule(FaultCommerceTimeout); err != nil {
		t.Fatalf("ResetRule unrelated failed: %v", err)
	}
	if !findScenarioStatus(t, reg.ListScenarios(), "commerce_uncertain_idempotency").Active {
		t.Fatal("scenario should remain active after resetting an unrelated rule")
	}
	// Resetting the scenario-owned rule clears the active marker.
	if _, err := reg.ResetRule(FaultCommerceUncertain); err != nil {
		t.Fatalf("ResetRule scenario rule failed: %v", err)
	}
	after := findScenarioStatus(t, reg.ListScenarios(), "commerce_uncertain_idempotency")
	if after.Active || after.StartedAt != nil {
		t.Fatalf("scenario still active after resetting its rule: %+v", after)
	}
}

func TestScenarioUnknownAndIdempotentReset(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	if _, err := reg.ApplyScenario("does_not_exist"); !errors.Is(err, ErrUnknownScenario) {
		t.Fatalf("ApplyScenario unknown err = %v, want ErrUnknownScenario", err)
	}
	if _, err := reg.ResetScenario("does_not_exist"); !errors.Is(err, ErrUnknownScenario) {
		t.Fatalf("ResetScenario unknown err = %v, want ErrUnknownScenario", err)
	}
	// Idempotent reset of an inactive known scenario disables its rules.
	if _, err := reg.UpdateRule(FaultCommerceUpstream5xx, UpdateRuleRequest{Enabled: new(true)}); err != nil {
		t.Fatalf("UpdateRule failed: %v", err)
	}
	reset, err := reg.ResetScenario("commerce_upstream_5xx")
	if err != nil {
		t.Fatalf("ResetScenario inactive failed: %v", err)
	}
	if reset.Active {
		t.Fatal("inactive scenario became active after reset")
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); err != nil {
		t.Fatalf("upstream rule still enabled after reset: %v", err)
	}
}

func TestScenarioProductionForbidden(t *testing.T) {
	t.Parallel()

	prod := NewRegistry("production", []string{"dev", "test"})
	if _, err := prod.ApplyScenario("commerce_timeout_fallback"); !errors.Is(err, ErrEnvironmentForbidden) {
		t.Fatalf("ApplyScenario in prod err = %v, want ErrEnvironmentForbidden", err)
	}
	for _, s := range prod.ListScenarios() {
		if s.Active {
			t.Errorf("scenario %s active in production", s.ID)
		}
	}
	if err := prod.ApplyCommerceFault(t.Context(), "get_order"); err != nil {
		t.Fatalf("ApplyCommerceFault in prod = %v, want nil", err)
	}
}

func TestScenarioConcurrentAccess(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				switch (i + j) % 4 {
				case 0:
					_, _ = reg.ApplyScenario("rag_context_truncation")
				case 1:
					_, _ = reg.ResetScenario("rag_context_truncation")
				case 2:
					_, _ = ApplyRAGTruncation(reg, "policy_search", []string{"c1", "c2"})
				default:
					_ = reg.ListScenarios()
				}
			}
		}(i)
	}
	wg.Wait()
}
