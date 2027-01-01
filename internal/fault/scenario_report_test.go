package fault

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newClockRegistry(start time.Time) (*Registry, *time.Time) {
	reg := newTestRegistry()
	now := start
	reg.now = func() time.Time { return now }
	return reg, &now
}

func TestScenarioApplyWithTTLSetsExpiresAtAndValidates(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	reg, _ := newClockRegistry(start)

	applied, err := reg.ApplyScenarioWithTTL("commerce_timeout_fallback", 60*time.Second)
	if err != nil {
		t.Fatalf("ApplyScenarioWithTTL failed: %v", err)
	}
	if applied.ExpiresAt == nil || !applied.ExpiresAt.Equal(start.Add(60*time.Second)) {
		t.Fatalf("expires_at = %v, want %v", applied.ExpiresAt, start.Add(60*time.Second))
	}
	if applied.Conclusion != scenarioConclusionRunning || applied.Passed {
		t.Fatalf("conclusion=%q passed=%v, want running/false", applied.Conclusion, applied.Passed)
	}

	if _, err := reg.ApplyScenarioWithTTL("commerce_timeout_fallback", 29*time.Second); !errors.Is(err, ErrInvalidScenarioTTL) {
		t.Fatalf("ttl below min err = %v, want ErrInvalidScenarioTTL", err)
	}
	if _, err := reg.ApplyScenarioWithTTL("commerce_timeout_fallback", 3601*time.Second); !errors.Is(err, ErrInvalidScenarioTTL) {
		t.Fatalf("ttl above max err = %v, want ErrInvalidScenarioTTL", err)
	}
	// Default TTL via the compatible ApplyScenario signature.
	def, err := reg.ApplyScenario("commerce_timeout_fallback")
	if err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	if def.ExpiresAt == nil || !def.ExpiresAt.Equal(start.Add(ScenarioDefaultTTL)) {
		t.Fatalf("default expires_at = %v, want %v", def.ExpiresAt, start.Add(ScenarioDefaultTTL))
	}
}

func TestScenarioAutoExpiryRestoresRulesAndMarksExpired(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	reg, now := newClockRegistry(start)

	if _, err := reg.ApplyScenarioWithTTL("commerce_timeout_fallback", 60*time.Second); err != nil {
		t.Fatalf("ApplyScenarioWithTTL failed: %v", err)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("in-drill fault err = %v, want DeadlineExceeded", err)
	}

	*now = start.Add(59 * time.Second)
	if !findScenarioStatus(t, reg.ListScenarios(), "commerce_timeout_fallback").Active {
		t.Fatal("scenario should still be active before TTL elapsed")
	}

	*now = start.Add(61 * time.Second)
	after := findScenarioStatus(t, reg.ListScenarios(), "commerce_timeout_fallback")
	if after.Active {
		t.Fatal("scenario still active after TTL elapsed")
	}
	if after.Conclusion != scenarioConclusionExpired {
		t.Fatalf("conclusion = %q, want expired", after.Conclusion)
	}
	if after.ExpiresAt != nil {
		t.Fatalf("expires_at should be cleared after expiry, got %v", after.ExpiresAt)
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); err != nil {
		t.Fatalf("fault still injected after expiry: %v", err)
	}
	for _, rule := range reg.Settings().Rules {
		if rule.Enabled {
			t.Errorf("rule %s still enabled after expiry", rule.FaultType)
		}
	}

	report, err := reg.GetScenarioReport("commerce_timeout_fallback")
	if err != nil {
		t.Fatalf("GetScenarioReport failed: %v", err)
	}
	if report.Conclusion != scenarioConclusionExpired || report.Status != scenarioReportStatusFinished {
		t.Fatalf("report conclusion=%q status=%q, want expired/finished", report.Conclusion, report.Status)
	}
	if report.FinishedAt == nil || !report.FinishedAt.Equal(start.Add(60*time.Second)) {
		t.Fatalf("finished_at = %v, want expiry instant", report.FinishedAt)
	}
	if report.ElapsedMS != 60000 || report.AffectedExecutions != 1 || report.RuleCounts[FaultCommerceTimeout] != 1 {
		t.Fatalf("unexpected expired report: %+v", report)
	}
	if len(report.Assertions) != 1 || !report.Assertions[0].Passed || report.Assertions[0].Observed != 1 || report.Assertions[0].Required != 1 {
		t.Fatalf("assertions = %+v, want passed observed=1", report.Assertions)
	}
	if len(report.RecentExecutions) != 1 {
		t.Fatalf("recent executions len = %d, want 1", len(report.RecentExecutions))
	}
}

func TestScenarioResetClearsExpiresAndKeepsReport(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	reg, now := newClockRegistry(start)

	if _, err := reg.ApplyScenarioWithTTL("commerce_upstream_5xx", 300*time.Second); err != nil {
		t.Fatalf("ApplyScenarioWithTTL failed: %v", err)
	}
	*now = start.Add(5 * time.Second)
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, ErrInjectedUpstream5xx) {
		t.Fatalf("upstream err = %v, want ErrInjectedUpstream5xx", err)
	}
	*now = start.Add(20 * time.Second)
	reset, err := reg.ResetScenario("commerce_upstream_5xx")
	if err != nil {
		t.Fatalf("ResetScenario failed: %v", err)
	}
	if reset.Active || reset.ExpiresAt != nil || reset.StartedAt != nil {
		t.Fatalf("reset status = %+v, want active/expires/started cleared", reset)
	}
	if reset.Conclusion != scenarioConclusionPassed {
		t.Fatalf("reset conclusion = %q, want passed", reset.Conclusion)
	}

	report, err := reg.GetScenarioReport("commerce_upstream_5xx")
	if err != nil {
		t.Fatalf("GetScenarioReport failed: %v", err)
	}
	if report.Conclusion != scenarioConclusionPassed || !report.Passed || report.FinishedAt == nil {
		t.Fatalf("reset report = %+v, want passed with finished_at", report)
	}
	if report.ElapsedMS != 20000 || report.AffectedExecutions != 1 || report.RuleCounts[FaultCommerceUpstream5xx] != 1 {
		t.Fatalf("unexpected reset report metrics: %+v", report)
	}

	// Failed conclusion when assertions never passed.
	if _, err := reg.ApplyScenario("rag_context_truncation"); err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	failed, err := reg.ResetScenario("rag_context_truncation")
	if err != nil {
		t.Fatalf("ResetScenario failed: %v", err)
	}
	if failed.Conclusion != scenarioConclusionFailed {
		t.Fatalf("failed reset conclusion = %q, want failed", failed.Conclusion)
	}
	failedReport, err := reg.GetScenarioReport("rag_context_truncation")
	if err != nil {
		t.Fatalf("GetScenarioReport failed: %v", err)
	}
	if failedReport.Conclusion != scenarioConclusionFailed || failedReport.Passed || failedReport.Assertions[0].Passed {
		t.Fatalf("failed report = %+v, want failed assertion", failedReport)
	}
}

func TestScenarioReportLiveAssertionsAndHistory(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	reg, now := newClockRegistry(start)

	// Disabled rules do not record historical executions before apply.
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); err != nil {
		t.Fatalf("pre-apply fault err = %v, want nil", err)
	}

	applied, err := reg.ApplyScenario("commerce_upstream_5xx")
	if err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	if applied.Conclusion != scenarioConclusionRunning || applied.Passed {
		t.Fatalf("applied conclusion=%q passed=%v, want running/false", applied.Conclusion, applied.Passed)
	}

	idle, err := reg.GetScenarioReport("commerce_timeout_fallback")
	if err != nil {
		t.Fatalf("idle report failed: %v", err)
	}
	if idle.Conclusion != scenarioConclusionIdle || idle.Status != scenarioReportStatusIdle || idle.StartedAt != nil {
		t.Fatalf("idle report = %+v", idle)
	}
	if idle.AffectedExecutions != 0 || len(idle.RecentExecutions) != 0 || len(idle.Assertions) != 1 || idle.Passed {
		t.Fatalf("idle report should have empty activity: %+v", idle)
	}

	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, ErrInjectedUpstream5xx) {
		t.Fatalf("drill fault err = %v", err)
	}
	*now = start.Add(10 * time.Second)
	running, err := reg.GetScenarioReport("commerce_upstream_5xx")
	if err != nil {
		t.Fatalf("GetScenarioReport failed: %v", err)
	}
	if running.Conclusion != scenarioConclusionPassed || !running.Passed || running.Status != scenarioReportStatusActive {
		t.Fatalf("live report = %+v, want passed active", running)
	}
	if running.StartedAt == nil || !running.StartedAt.Equal(start) || running.ExpiresAt == nil || running.FinishedAt != nil {
		t.Fatalf("live report timestamps = %+v", running)
	}
	if running.ElapsedMS != 10000 || running.AffectedExecutions != 1 || running.RuleCounts[FaultCommerceUpstream5xx] != 1 {
		t.Fatalf("live report metrics = %+v", running)
	}
	if len(running.Assertions) != 1 || running.Assertions[0].Key != "upstream_5xx_triggered" ||
		running.Assertions[0].Observed != 1 || running.Assertions[0].Required != 1 || !running.Assertions[0].Passed {
		t.Fatalf("live assertions = %+v", running.Assertions)
	}
	if len(running.RecentExecutions) != 1 || running.RecentExecutions[0].FaultType != FaultCommerceUpstream5xx {
		t.Fatalf("recent executions = %+v", running.RecentExecutions)
	}

	status := findScenarioStatus(t, reg.ListScenarios(), "commerce_upstream_5xx")
	if status.Conclusion != scenarioConclusionPassed || !status.Passed || status.ElapsedMS != 10000 {
		t.Fatalf("status = %+v, want passed elapsed 10000", status)
	}
}

func TestScenarioReportRecentExecutionsBounded(t *testing.T) {
	t.Parallel()

	start := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	reg, now := newClockRegistry(start)
	if _, err := reg.ApplyScenario("commerce_timeout_fallback"); err != nil {
		t.Fatalf("ApplyScenario failed: %v", err)
	}
	for i := 0; i < 12; i++ {
		*now = start.Add(time.Duration(i+1) * time.Second)
		if err := reg.ApplyCommerceFault(t.Context(), "get_order"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("fault %d err = %v", i, err)
		}
	}
	report, err := reg.GetScenarioReport("commerce_timeout_fallback")
	if err != nil {
		t.Fatalf("GetScenarioReport failed: %v", err)
	}
	if report.AffectedExecutions != 12 || report.RuleCounts[FaultCommerceTimeout] != 12 {
		t.Fatalf("report counts = affected %d rules %+v", report.AffectedExecutions, report.RuleCounts)
	}
	if len(report.RecentExecutions) != scenarioReportRecentLimit {
		t.Fatalf("recent executions len = %d, want %d", len(report.RecentExecutions), scenarioReportRecentLimit)
	}
	if !report.RecentExecutions[0].CreatedAt.Equal(start.Add(12 * time.Second)) {
		t.Fatalf("recent executions should be newest first, got %v", report.RecentExecutions[0].CreatedAt)
	}
}

func TestScenarioReportUnknownScenario(t *testing.T) {
	t.Parallel()

	reg := newTestRegistry()
	if _, err := reg.GetScenarioReport("does_not_exist"); !errors.Is(err, ErrUnknownScenario) {
		t.Fatalf("GetScenarioReport unknown err = %v, want ErrUnknownScenario", err)
	}
}
