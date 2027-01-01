package evalstudio

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ExperimentStatus tracks the lifecycle of a prompt optimization experiment.
type ExperimentStatus string

const (
	ExperimentDraft      ExperimentStatus = "draft"
	ExperimentValidated  ExperimentStatus = "validated"
	ExperimentApproved   ExperimentStatus = "approved"
	ExperimentPromoted   ExperimentStatus = "promoted"
	ExperimentRejected   ExperimentStatus = "rejected"
	ExperimentRolledBack ExperimentStatus = "rolled_back"
)

// ExperimentVerdict classifies offline validation outcomes for a candidate prompt revision.
type ExperimentVerdict string

const (
	VerdictPromote ExperimentVerdict = "PROMOTE"
	VerdictRetest  ExperimentVerdict = "RETEST"
	VerdictReject  ExperimentVerdict = "REJECT"
)

var (
	// ErrExperimentNotFound is returned when an experiment ID does not exist.
	ErrExperimentNotFound = errors.New("evalstudio: experiment not found")
	// ErrInvalidExperimentState is returned when a transition violates the approval/promotion gate.
	ErrInvalidExperimentState = errors.New("evalstudio: invalid experiment state transition")
)

// PromptRevision captures an immutable prompt candidate snapshot with a content hash.
type PromptRevision struct {
	Key       string    `json:"key"`
	Version   string    `json:"version"`
	Content   string    `json:"content"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// NewPromptRevision constructs a PromptRevision with a computed SHA-256 digest.
func NewPromptRevision(key, version, content string) PromptRevision {
	sum := sha256.Sum256([]byte(content))
	return PromptRevision{
		Key:       strings.TrimSpace(key),
		Version:   strings.TrimSpace(version),
		Content:   content,
		SHA256:    hex.EncodeToString(sum[:]),
		CreatedAt: time.Now().UTC(),
	}
}

// VariantMetrics summarizes offline or A/B evaluation metrics for one prompt revision.
type VariantMetrics struct {
	Variant          string  `json:"variant"`
	Version          string  `json:"version"`
	SampleCount      int     `json:"sample_count"`
	PassCount        int     `json:"pass_count"`
	CriticalFailures int     `json:"critical_failures"`
	AvgScore         float64 `json:"avg_score"`
	AvgLatencyMS     float64 `json:"avg_latency_ms,omitzero"`
	TotalTokens      int     `json:"total_tokens,omitzero"`
}

// PassRate returns the percentage of passing samples in [0, 100].
func (m VariantMetrics) PassRate() float64 {
	if m.SampleCount <= 0 {
		return 0
	}
	return float64(m.PassCount) / float64(m.SampleCount) * 100
}

// ExperimentApproval records the human review decision before promotion.
type ExperimentApproval struct {
	Decision  string    `json:"decision"`
	Reviewer  string    `json:"reviewer"`
	Note      string    `json:"note,omitempty"`
	DecidedAt time.Time `json:"decided_at"`
}

// Experiment binds a baseline and candidate prompt revision to validation metrics,
// a deterministic gate verdict, human approval, and promotion/rollback state.
type Experiment struct {
	ID               string              `json:"id"`
	WorkspaceID      string              `json:"workspace_id"`
	Objective        string              `json:"objective"`
	Baseline         PromptRevision      `json:"baseline"`
	Candidate        PromptRevision      `json:"candidate"`
	BaselineMetrics  *VariantMetrics     `json:"baseline_metrics,omitempty"`
	CandidateMetrics *VariantMetrics     `json:"candidate_metrics,omitempty"`
	Verdict          ExperimentVerdict   `json:"verdict,omitempty"`
	VerdictReason    string              `json:"verdict_reason,omitempty"`
	Approval         *ExperimentApproval `json:"approval,omitempty"`
	Status           ExperimentStatus    `json:"status"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}

// EvaluateExperimentVerdict deterministically classifies candidate vs baseline metrics.
// Any critical failure or score regression > 1.0 point rejects promotion; fewer than
// minSamples requests a retest.
func EvaluateExperimentVerdict(baseline, candidate VariantMetrics, minSamples int) (ExperimentVerdict, string) {
	if minSamples <= 0 {
		minSamples = 5
	}
	for _, m := range []VariantMetrics{baseline, candidate} {
		if m.SampleCount < 0 || m.PassCount < 0 || m.PassCount > m.SampleCount || m.CriticalFailures < 0 || m.CriticalFailures > m.SampleCount || math.IsNaN(m.AvgScore) || m.AvgScore < 0 || m.AvgScore > 100 {
			return VerdictReject, "invalid validation metrics"
		}
	}
	if candidate.CriticalFailures > 0 {
		return VerdictReject, fmt.Sprintf("candidate recorded %d critical failure(s)", candidate.CriticalFailures)
	}
	if baseline.SampleCount < minSamples {
		return VerdictRetest, fmt.Sprintf("baseline sample_count=%d below minimum %d", baseline.SampleCount, minSamples)
	}
	if candidate.SampleCount < minSamples {
		return VerdictRetest, fmt.Sprintf("candidate sample_count=%d below minimum %d", candidate.SampleCount, minSamples)
	}
	if candidate.SampleCount != baseline.SampleCount {
		return VerdictRetest, "baseline and candidate coverage differs"
	}
	decision := ExperimentVerdict(ComputeReleaseDecision(candidate.SampleCount, baseline.SampleCount, candidate.CriticalFailures, candidate.AvgScore))
	if decision == VerdictReject {
		return decision, "candidate failed the Eval Studio release gate"
	}
	delta := candidate.AvgScore - baseline.AvgScore
	if delta < -1.0 {
		return VerdictReject, fmt.Sprintf("candidate avg_score regressed by %.2f points", -delta)
	}
	if candidate.PassRate()+0.01 < baseline.PassRate()-2.0 {
		return VerdictReject, fmt.Sprintf("candidate pass rate %.1f%% below baseline %.1f%%", candidate.PassRate(), baseline.PassRate())
	}
	if decision == VerdictRetest {
		return decision, "candidate needs a retest under the Eval Studio release gate"
	}
	if delta >= 0 {
		return VerdictPromote, fmt.Sprintf("candidate passed zero-critical gate with +%.2f score delta", delta)
	}
	return VerdictRetest, fmt.Sprintf("candidate score delta %.2f within margin; retest recommended", delta)
}

// ExperimentManager manages prompt optimization experiments in memory with strict
// human-approval gates before promotion and instant rollback support.
type ExperimentManager struct {
	mu          sync.RWMutex
	experiments map[string]Experiment
	minSamples  int
}

// NewExperimentManager creates an ExperimentManager with the given minimum sample threshold.
func NewExperimentManager(minSamples int) *ExperimentManager {
	if minSamples <= 0 {
		minSamples = 5
	}
	return &ExperimentManager{
		experiments: make(map[string]Experiment),
		minSamples:  minSamples,
	}
}

// Create starts a new draft prompt optimization experiment.
func (m *ExperimentManager) Create(workspaceID, objective string, baseline, candidate PromptRevision) (Experiment, error) {
	if strings.TrimSpace(objective) == "" {
		return Experiment{}, fmt.Errorf("%w: objective is required", ErrInvalidExperimentState)
	}
	if strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(baseline.Content) == "" || baseline.Key == "" || baseline.Key != candidate.Key {
		return Experiment{}, fmt.Errorf("%w: workspace and matching prompt revisions required", ErrInvalidExperimentState)
	}
	if strings.TrimSpace(candidate.Content) == "" {
		return Experiment{}, fmt.Errorf("%w: candidate prompt content is required", ErrInvalidExperimentState)
	}
	now := time.Now().UTC()
	exp := Experiment{
		ID:          "exp_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:12],
		WorkspaceID: strings.TrimSpace(workspaceID),
		Objective:   strings.TrimSpace(objective),
		Baseline:    baseline,
		Candidate:   candidate,
		Status:      ExperimentDraft,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	m.mu.Lock()
	m.experiments[exp.ID] = exp
	m.mu.Unlock()
	return exp, nil
}

// RecordValidation attaches baseline & candidate metrics and computes the deterministic gate verdict.
func (m *ExperimentManager) RecordValidation(id string, baseline, candidate VariantMetrics) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[id]
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentDraft && exp.Status != ExperimentValidated {
		return Experiment{}, fmt.Errorf("%w: cannot validate from %s", ErrInvalidExperimentState, exp.Status)
	}
	verdict, reason := EvaluateExperimentVerdict(baseline, candidate, m.minSamples)
	exp.BaselineMetrics = new(baseline)
	exp.CandidateMetrics = new(candidate)
	exp.Verdict = verdict
	exp.VerdictReason = reason
	exp.Status = ExperimentValidated
	exp.UpdatedAt = time.Now().UTC()
	m.experiments[id] = exp
	return exp, nil
}

// Review records a human approval or rejection decision on a validated experiment.
func (m *ExperimentManager) Review(id, reviewer string, approve bool, note string) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[id]
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentValidated {
		return Experiment{}, fmt.Errorf("%w: review requires validated status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	if strings.TrimSpace(reviewer) == "" {
		return Experiment{}, fmt.Errorf("%w: reviewer required", ErrInvalidExperimentState)
	}
	if approve && exp.Verdict != VerdictPromote {
		return Experiment{}, fmt.Errorf("%w: cannot approve non-promotable verdict (%s)", ErrInvalidExperimentState, exp.VerdictReason)
	}
	now := time.Now().UTC()
	decision := "rejected"
	exp.Status = ExperimentRejected
	if approve {
		decision = "approved"
		exp.Status = ExperimentApproved
	}
	exp.Approval = &ExperimentApproval{
		Decision:  decision,
		Reviewer:  strings.TrimSpace(reviewer),
		Note:      strings.TrimSpace(note),
		DecidedAt: now,
	}
	exp.UpdatedAt = now
	m.experiments[id] = exp
	return exp, nil
}

// Promote activates an approved candidate revision and returns the promoted PromptRevision.
func (m *ExperimentManager) Promote(id string) (Experiment, PromptRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[id]
	if !ok {
		return Experiment{}, PromptRevision{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentApproved {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: promote requires approved status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	exp.Status = ExperimentPromoted
	exp.UpdatedAt = time.Now().UTC()
	m.experiments[id] = exp
	return exp, exp.Candidate, nil
}

// Rollback reverts a promoted experiment back to its baseline revision.
func (m *ExperimentManager) Rollback(id, reviewer, note string) (Experiment, PromptRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok := m.experiments[id]
	if !ok {
		return Experiment{}, PromptRevision{}, ErrExperimentNotFound
	}
	if strings.TrimSpace(reviewer) == "" {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: reviewer required", ErrInvalidExperimentState)
	}
	if exp.Status != ExperimentPromoted {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: rollback requires promoted status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	now := time.Now().UTC()
	exp.Status = ExperimentRolledBack
	exp.Approval = &ExperimentApproval{
		Decision:  "rolled_back",
		Reviewer:  strings.TrimSpace(reviewer),
		Note:      strings.TrimSpace(note),
		DecidedAt: now,
	}
	exp.UpdatedAt = now
	m.experiments[id] = exp
	return exp, exp.Baseline, nil
}

// List returns experiments (optionally filtered by workspaceID) ordered newest first.
func (m *ExperimentManager) List(workspaceID string) []Experiment {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Experiment, 0, len(m.experiments))
	for _, exp := range m.experiments {
		if workspaceID != "" && exp.WorkspaceID != workspaceID {
			continue
		}
		out = append(out, exp)
	}
	slices.SortFunc(out, func(a, b Experiment) int {
		if a.UpdatedAt.After(b.UpdatedAt) {
			return -1
		}
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return 1
		}
		return 0
	})
	return out
}
