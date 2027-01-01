package fault

import (
	"fmt"
	"time"
)

const (
	scenarioConclusionIdle    = "idle"
	scenarioConclusionRunning = "running"
	scenarioConclusionPassed  = "passed"
	scenarioConclusionFailed  = "failed"
	scenarioConclusionExpired = "expired"

	scenarioReportStatusActive   = "active"
	scenarioReportStatusFinished = "finished"
	scenarioReportStatusIdle     = "idle"

	scenarioReportRecentLimit = 10
)

type scenarioFinishReason int

const (
	scenarioFinishReset scenarioFinishReason = iota
	scenarioFinishExpired
	scenarioFinishReplaced
)

// ScenarioAssertion is one assertion result included in a drill scenario report.
type ScenarioAssertion struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	FaultType string `json:"fault_type,omitempty"`
	Observed  int    `json:"observed"`
	Required  int    `json:"required"`
	Passed    bool   `json:"passed"`
}

// ScenarioReport summarizes a drill scenario run, its assertions, and fault activity.
type ScenarioReport struct {
	ScenarioID         string              `json:"scenario_id"`
	Title              string              `json:"title"`
	Description        string              `json:"description,omitempty"`
	Category           string              `json:"category,omitempty"`
	RiskLevel          string              `json:"risk_level,omitempty"`
	Stage              string              `json:"stage,omitempty"`
	Status             string              `json:"status"`
	Conclusion         string              `json:"conclusion"`
	Passed             bool                `json:"passed"`
	StartedAt          *time.Time          `json:"started_at,omitempty"`
	ExpiresAt          *time.Time          `json:"expires_at,omitempty"`
	FinishedAt         *time.Time          `json:"finished_at,omitempty"`
	ElapsedMS          int64               `json:"elapsed_ms"`
	Assertions         []ScenarioAssertion `json:"assertions"`
	AffectedExecutions int                 `json:"affected_executions"`
	RuleCounts         map[string]int      `json:"rule_counts"`
	RecentExecutions   []Execution         `json:"recent_executions"`
	GeneratedAt        time.Time           `json:"generated_at"`
}

func (r *Registry) nowTime() time.Time {
	if r.now != nil {
		return r.now().UTC()
	}
	return time.Now().UTC()
}

// expireScenarioLocked lazily ends the active scenario once its TTL has elapsed.
// Caller must hold r.mu for writing.
func (r *Registry) expireScenarioLocked() {
	if r.activeScenario == "" || r.scenarioStartedAt.IsZero() || r.scenarioExpiresAt.IsZero() {
		return
	}
	if r.nowTime().Before(r.scenarioExpiresAt) {
		return
	}
	r.finishScenarioLocked(r.activeScenario, scenarioFinishExpired, r.scenarioExpiresAt)
}

// finishScenarioLocked snapshots the running scenario, restores its rules to disabled defaults,
// clears the active markers and stores the report as the most recent finished run.
// Caller must hold r.mu for writing.
func (r *Registry) finishScenarioLocked(scenarioID string, reason scenarioFinishReason, finishedAt time.Time) {
	def, ok := findScenario(scenarioID)
	if !ok || r.scenarioStartedAt.IsZero() {
		r.activeScenario = ""
		r.scenarioStartedAt = time.Time{}
		r.scenarioExpiresAt = time.Time{}
		return
	}
	now := r.nowTime()
	finished := finishedAt.UTC()
	report := r.buildScenarioReportLocked(def, scenarioReportStatusFinished, now)
	report.FinishedAt = &finished
	report.ElapsedMS = max(0, finished.Sub(r.scenarioStartedAt).Milliseconds())
	report.Passed = allAssertionsPassed(report.Assertions)
	switch reason {
	case scenarioFinishExpired:
		report.Conclusion = scenarioConclusionExpired
	case scenarioFinishReset, scenarioFinishReplaced:
		if report.Passed {
			report.Conclusion = scenarioConclusionPassed
		} else {
			report.Conclusion = scenarioConclusionFailed
		}
	}
	report.GeneratedAt = now

	for _, spec := range def.Rules {
		if base, hasDefault := r.defaults[spec.FaultType]; hasDefault {
			base.Enabled = false
			r.rules[spec.FaultType] = base
		}
	}
	r.activeScenario = ""
	r.scenarioStartedAt = time.Time{}
	r.scenarioExpiresAt = time.Time{}
	snapshot := cloneScenarioReport(report)
	r.lastScenarioReport = &snapshot
}

// GetScenarioReport returns the live or most recent finished report for a known drill scenario.
func (r *Registry) GetScenarioReport(id string) (ScenarioReport, error) {
	def, ok := findScenario(id)
	if !ok {
		return ScenarioReport{}, fmt.Errorf("%w: %q", ErrUnknownScenario, id)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireScenarioLocked()

	now := r.nowTime()
	if r.activeScenario == id && !r.scenarioStartedAt.IsZero() {
		report := r.buildScenarioReportLocked(def, scenarioReportStatusActive, now)
		report.Passed = allAssertionsPassed(report.Assertions)
		if report.Passed {
			report.Conclusion = scenarioConclusionPassed
		} else {
			report.Conclusion = scenarioConclusionRunning
		}
		return report, nil
	}
	if r.lastScenarioReport != nil && r.lastScenarioReport.ScenarioID == id {
		report := cloneScenarioReport(*r.lastScenarioReport)
		report.GeneratedAt = now
		return report, nil
	}
	return r.buildIdleReportLocked(def, now), nil
}

func (r *Registry) buildScenarioReportLocked(def scenarioDef, status string, now time.Time) ScenarioReport {
	started := r.scenarioStartedAt
	report := ScenarioReport{
		ScenarioID:       def.ID,
		Title:            def.Title,
		Description:      def.Description,
		Category:         def.Category,
		RiskLevel:        def.RiskLevel,
		Stage:            def.Stage,
		Status:           status,
		Conclusion:       scenarioConclusionRunning,
		StartedAt:        &started,
		Assertions:       make([]ScenarioAssertion, 0, len(def.Checks)),
		RuleCounts:       map[string]int{},
		RecentExecutions: []Execution{},
		GeneratedAt:      now,
	}
	if !r.scenarioExpiresAt.IsZero() {
		expires := r.scenarioExpiresAt
		report.ExpiresAt = &expires
	}
	report.ElapsedMS = max(0, now.Sub(started).Milliseconds())

	active := r.scenarioExecutionsSinceLocked(started)
	report.AffectedExecutions = len(active)
	for _, ex := range active {
		report.RuleCounts[ex.FaultType]++
	}
	for i := len(active) - 1; i >= 0 && len(report.RecentExecutions) < scenarioReportRecentLimit; i-- {
		report.RecentExecutions = append(report.RecentExecutions, active[i])
	}
	for _, check := range def.Checks {
		observed := 0
		for _, ex := range active {
			if ex.FaultType == check.FaultType {
				observed++
			}
		}
		report.Assertions = append(report.Assertions, ScenarioAssertion{
			Key:       check.ID,
			Label:     check.Label,
			FaultType: check.FaultType,
			Observed:  observed,
			Required:  check.MinCount,
			Passed:    observed >= check.MinCount,
		})
	}
	return report
}

func (r *Registry) buildIdleReportLocked(def scenarioDef, now time.Time) ScenarioReport {
	report := ScenarioReport{
		ScenarioID:       def.ID,
		Title:            def.Title,
		Description:      def.Description,
		Category:         def.Category,
		RiskLevel:        def.RiskLevel,
		Stage:            def.Stage,
		Status:           scenarioReportStatusIdle,
		Conclusion:       scenarioConclusionIdle,
		Assertions:       make([]ScenarioAssertion, 0, len(def.Checks)),
		RuleCounts:       map[string]int{},
		RecentExecutions: []Execution{},
		GeneratedAt:      now,
	}
	for _, check := range def.Checks {
		report.Assertions = append(report.Assertions, ScenarioAssertion{
			Key:       check.ID,
			Label:     check.Label,
			FaultType: check.FaultType,
			Observed:  0,
			Required:  check.MinCount,
			Passed:    false,
		})
	}
	return report
}

func (r *Registry) scenarioExecutionsSinceLocked(started time.Time) []Execution {
	out := make([]Execution, 0, len(r.executions))
	for _, ex := range r.executions {
		if !ex.CreatedAt.Before(started) {
			out = append(out, ex)
		}
	}
	return out
}

func allAssertionsPassed(assertions []ScenarioAssertion) bool {
	if len(assertions) == 0 {
		return false
	}
	for _, assertion := range assertions {
		if !assertion.Passed {
			return false
		}
	}
	return true
}

func cloneScenarioReport(report ScenarioReport) ScenarioReport {
	out := report
	if report.StartedAt != nil {
		t := *report.StartedAt
		out.StartedAt = &t
	}
	if report.ExpiresAt != nil {
		t := *report.ExpiresAt
		out.ExpiresAt = &t
	}
	if report.FinishedAt != nil {
		t := *report.FinishedAt
		out.FinishedAt = &t
	}
	out.Assertions = append([]ScenarioAssertion(nil), report.Assertions...)
	out.RecentExecutions = append([]Execution(nil), report.RecentExecutions...)
	out.RuleCounts = make(map[string]int, len(report.RuleCounts))
	for k, v := range report.RuleCounts {
		out.RuleCounts[k] = v
	}
	return out
}
