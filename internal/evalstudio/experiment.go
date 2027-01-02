package evalstudio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ExperimentStatus tracks the lifecycle of a prompt optimization experiment.
type ExperimentStatus string

const (
	ExperimentDraft      ExperimentStatus = "draft"
	ExperimentValidated  ExperimentStatus = "validated"
	ExperimentApproved   ExperimentStatus = "approved"
	ExperimentRunningAB  ExperimentStatus = "experiment_running"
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

// PromptExperimentStore persists prompt optimization experiments so approvals,
// promotions, and rollbacks survive service restarts.
type PromptExperimentStore interface {
	UpsertPromptExperiment(ctx context.Context, exp Experiment) error
	ListPromptExperiments(ctx context.Context, workspaceID string) ([]Experiment, error)
}

// ExperimentManager manages prompt optimization experiments in memory with strict
// human-approval gates before promotion and instant rollback support. When a store
// is attached, every successful transition is written through to durable storage.
type ExperimentManager struct {
	mu          sync.RWMutex
	experiments map[string]Experiment
	minSamples  int
	store       PromptExperimentStore
}

// NewExperimentManager creates an in-memory ExperimentManager with the given minimum sample threshold.
func NewExperimentManager(minSamples int) *ExperimentManager {
	return NewExperimentManagerWithStore(minSamples, nil)
}

// NewExperimentManagerWithStore creates an ExperimentManager backed by an optional durable store.
func NewExperimentManagerWithStore(minSamples int, store PromptExperimentStore) *ExperimentManager {
	if minSamples <= 0 {
		minSamples = 5
	}
	return &ExperimentManager{
		experiments: make(map[string]Experiment),
		minSamples:  minSamples,
		store:       store,
	}
}

// SetStore attaches or replaces the persistence backend while keeping cached experiments.
func (m *ExperimentManager) SetStore(store PromptExperimentStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

// experimentNow keeps manager timestamps at PostgreSQL timestamptz microsecond precision
// so persisted round-trips preserve the exact JSON representation.
func experimentNow() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}

func (m *ExperimentManager) persistLocked(ctx context.Context, exp Experiment) error {
	if m.store == nil {
		return nil
	}
	if err := m.store.UpsertPromptExperiment(ctx, exp); err != nil {
		return fmt.Errorf("persist prompt experiment %s: %w", exp.ID, err)
	}
	return nil
}

func (m *ExperimentManager) lookupLocked(ctx context.Context, id string) (Experiment, bool, error) {
	if exp, ok := m.experiments[id]; ok {
		return exp, true, nil
	}
	if m.store == nil {
		return Experiment{}, false, nil
	}
	persisted, err := m.store.ListPromptExperiments(ctx, "")
	if err != nil {
		return Experiment{}, false, fmt.Errorf("load prompt experiments: %w", err)
	}
	for _, exp := range persisted {
		if _, exists := m.experiments[exp.ID]; !exists {
			m.experiments[exp.ID] = exp
		}
	}
	exp, ok := m.experiments[id]
	return exp, ok, nil
}

func (m *ExperimentManager) experiment(id string) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, err
	}
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	return exp, nil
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
	now := experimentNow()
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
	defer m.mu.Unlock()
	if err := m.persistLocked(context.Background(), exp); err != nil {
		return Experiment{}, err
	}
	m.experiments[exp.ID] = exp
	return exp, nil
}

// RecordValidation attaches baseline & candidate metrics and computes the deterministic gate verdict.
func (m *ExperimentManager) RecordValidation(id string, baseline, candidate VariantMetrics) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, err
	}
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentDraft && exp.Status != ExperimentValidated {
		return Experiment{}, fmt.Errorf("%w: cannot validate from %s", ErrInvalidExperimentState, exp.Status)
	}
	verdict, reason := EvaluateExperimentVerdict(baseline, candidate, m.minSamples)
	updated := exp
	updated.BaselineMetrics = new(baseline)
	updated.CandidateMetrics = new(candidate)
	updated.Verdict = verdict
	updated.VerdictReason = reason
	updated.Status = ExperimentValidated
	updated.UpdatedAt = experimentNow()
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, err
	}
	m.experiments[id] = updated
	return updated, nil
}

// Review records a human approval or rejection decision on a validated experiment.
func (m *ExperimentManager) Review(id, reviewer string, approve bool, note string) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, err
	}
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
	now := experimentNow()
	decision := "rejected"
	updated := exp
	updated.Status = ExperimentRejected
	if approve {
		decision = "approved"
		updated.Status = ExperimentApproved
	}
	updated.Approval = &ExperimentApproval{
		Decision:  decision,
		Reviewer:  strings.TrimSpace(reviewer),
		Note:      strings.TrimSpace(note),
		DecidedAt: now,
	}
	updated.UpdatedAt = now
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, err
	}
	m.experiments[id] = updated
	return updated, nil
}

// StartOnlineAB puts a validated/approved PROMOTE experiment into live conversation-sticky A/B traffic.
// At most one experiment per workspace may run online A/B at a time.
func (m *ExperimentManager) StartOnlineAB(id string) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, err
	}
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentValidated && exp.Status != ExperimentApproved {
		return Experiment{}, fmt.Errorf("%w: start-ab requires validated or approved status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	if exp.Verdict != VerdictPromote {
		return Experiment{}, fmt.Errorf("%w: start-ab requires PROMOTE verdict, got %s", ErrInvalidExperimentState, exp.Verdict)
	}
	for otherID, other := range m.experiments {
		if otherID != id && other.WorkspaceID == exp.WorkspaceID && other.Status == ExperimentRunningAB {
			return Experiment{}, fmt.Errorf("%w: workspace already has running A/B experiment %s", ErrInvalidExperimentState, otherID)
		}
	}
	updated := exp
	updated.Status = ExperimentRunningAB
	updated.UpdatedAt = experimentNow()
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, err
	}
	m.experiments[id] = updated
	return updated, nil
}

// StopOnlineAB halts live A/B traffic and restores approved (if previously approved) or validated status.
func (m *ExperimentManager) StopOnlineAB(id string) (Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, err
	}
	if !ok {
		return Experiment{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentRunningAB {
		return Experiment{}, fmt.Errorf("%w: stop-ab requires experiment_running status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	updated := exp
	if exp.Approval != nil && exp.Approval.Decision == "approved" {
		updated.Status = ExperimentApproved
	} else {
		updated.Status = ExperimentValidated
	}
	updated.UpdatedAt = experimentNow()
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, err
	}
	m.experiments[id] = updated
	return updated, nil
}

// Promote activates an approved candidate revision and returns the promoted PromptRevision.
func (m *ExperimentManager) Promote(id string) (Experiment, PromptRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, PromptRevision{}, err
	}
	if !ok {
		return Experiment{}, PromptRevision{}, ErrExperimentNotFound
	}
	if exp.Status != ExperimentApproved {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: promote requires approved status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	updated := exp
	updated.Status = ExperimentPromoted
	updated.UpdatedAt = experimentNow()
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, PromptRevision{}, err
	}
	m.experiments[id] = updated
	return updated, updated.Candidate, nil
}

// Rollback reverts a promoted experiment back to its baseline revision.
func (m *ExperimentManager) Rollback(id, reviewer, note string) (Experiment, PromptRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exp, ok, err := m.lookupLocked(context.Background(), id)
	if err != nil {
		return Experiment{}, PromptRevision{}, err
	}
	if !ok {
		return Experiment{}, PromptRevision{}, ErrExperimentNotFound
	}
	if strings.TrimSpace(reviewer) == "" {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: reviewer required", ErrInvalidExperimentState)
	}
	if exp.Status != ExperimentPromoted {
		return Experiment{}, PromptRevision{}, fmt.Errorf("%w: rollback requires promoted status, got %s", ErrInvalidExperimentState, exp.Status)
	}
	now := experimentNow()
	updated := exp
	updated.Status = ExperimentRolledBack
	updated.Approval = &ExperimentApproval{
		Decision:  "rolled_back",
		Reviewer:  strings.TrimSpace(reviewer),
		Note:      strings.TrimSpace(note),
		DecidedAt: now,
	}
	updated.UpdatedAt = now
	if err := m.persistLocked(context.Background(), updated); err != nil {
		return Experiment{}, PromptRevision{}, err
	}
	m.experiments[id] = updated
	return updated, updated.Baseline, nil
}

// List returns experiments (optionally filtered by workspaceID) ordered newest first.
// When durable storage is attached, persisted history is merged into the cache first.
func (m *ExperimentManager) List(workspaceID string) []Experiment {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.store != nil {
		if persisted, err := m.store.ListPromptExperiments(context.Background(), workspaceID); err == nil {
			for _, exp := range persisted {
				m.experiments[exp.ID] = exp
			}
		}
	}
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
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

type pgPromptExperimentStore struct {
	queries *sqlc.Queries
}

func newPGPromptExperimentStore(queries *sqlc.Queries) PromptExperimentStore {
	if queries == nil {
		return nil
	}
	return &pgPromptExperimentStore{queries: queries}
}

// UpsertPromptExperiment persists the complete experiment snapshot as JSONB columns
// plus denormalized workspace/status/timestamps for querying and ordering.
func (s *pgPromptExperimentStore) UpsertPromptExperiment(ctx context.Context, exp Experiment) error {
	if s == nil || s.queries == nil {
		return errors.New("evalstudio: prompt experiment store queries unconfigured")
	}
	workspaceID, err := uuid.Parse(strings.TrimSpace(exp.WorkspaceID))
	if err != nil {
		return fmt.Errorf("evalstudio: invalid prompt experiment workspace_id %q: %w", exp.WorkspaceID, err)
	}
	baselinePrompt, err := json.Marshal(exp.Baseline)
	if err != nil {
		return fmt.Errorf("evalstudio: marshal baseline prompt: %w", err)
	}
	candidatePrompt, err := json.Marshal(exp.Candidate)
	if err != nil {
		return fmt.Errorf("evalstudio: marshal candidate prompt: %w", err)
	}
	baselineMetrics, err := marshalOptionalExperimentJSON(exp.BaselineMetrics)
	if err != nil {
		return fmt.Errorf("evalstudio: marshal baseline metrics: %w", err)
	}
	candidateMetrics, err := marshalOptionalExperimentJSON(exp.CandidateMetrics)
	if err != nil {
		return fmt.Errorf("evalstudio: marshal candidate metrics: %w", err)
	}
	approval, err := marshalOptionalExperimentJSON(exp.Approval)
	if err != nil {
		return fmt.Errorf("evalstudio: marshal experiment approval: %w", err)
	}
	if _, err := s.queries.UpsertPromptExperiment(ctx, sqlc.UpsertPromptExperimentParams{
		ID:               exp.ID,
		WorkspaceID:      toPGUUID(workspaceID),
		Objective:        exp.Objective,
		Status:           string(exp.Status),
		Verdict:          string(exp.Verdict),
		VerdictReason:    exp.VerdictReason,
		BaselinePrompt:   baselinePrompt,
		CandidatePrompt:  candidatePrompt,
		BaselineMetrics:  baselineMetrics,
		CandidateMetrics: candidateMetrics,
		Approval:         approval,
		CreatedAt:        pgtype.Timestamptz{Time: exp.CreatedAt.UTC(), Valid: true},
		UpdatedAt:        pgtype.Timestamptz{Time: exp.UpdatedAt.UTC(), Valid: true},
	}); err != nil {
		return fmt.Errorf("evalstudio: upsert prompt experiment %s: %w", exp.ID, err)
	}
	return nil
}

// ListPromptExperiments loads all persisted experiments for a workspace (or every
// workspace when workspaceID is empty) ordered newest first.
func (s *pgPromptExperimentStore) ListPromptExperiments(ctx context.Context, workspaceID string) ([]Experiment, error) {
	if s == nil || s.queries == nil {
		return nil, errors.New("evalstudio: prompt experiment store queries unconfigured")
	}
	var (
		rows []sqlc.PromptExperiment
		err  error
	)
	if trimmed := strings.TrimSpace(workspaceID); trimmed == "" {
		rows, err = s.queries.ListAllPromptExperiments(ctx)
	} else {
		parsed, parseErr := uuid.Parse(trimmed)
		if parseErr != nil {
			return nil, fmt.Errorf("evalstudio: invalid prompt experiment workspace_id %q: %w", workspaceID, parseErr)
		}
		rows, err = s.queries.ListPromptExperiments(ctx, toPGUUID(parsed))
	}
	if err != nil {
		return nil, fmt.Errorf("evalstudio: list prompt experiments: %w", err)
	}
	out := make([]Experiment, 0, len(rows))
	for _, row := range rows {
		exp, convErr := experimentFromRow(row)
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, exp)
	}
	return out, nil
}

func experimentFromRow(row sqlc.PromptExperiment) (Experiment, error) {
	if !row.WorkspaceID.Valid {
		return Experiment{}, fmt.Errorf("evalstudio: prompt experiment %s has invalid workspace_id", row.ID)
	}
	if !row.CreatedAt.Valid || !row.UpdatedAt.Valid {
		return Experiment{}, fmt.Errorf("evalstudio: prompt experiment %s has invalid timestamps", row.ID)
	}
	exp := Experiment{
		ID:            row.ID,
		WorkspaceID:   uuid.UUID(row.WorkspaceID.Bytes).String(),
		Objective:     row.Objective,
		Status:        ExperimentStatus(row.Status),
		Verdict:       ExperimentVerdict(row.Verdict),
		VerdictReason: row.VerdictReason,
		CreatedAt:     row.CreatedAt.Time.UTC(),
		UpdatedAt:     row.UpdatedAt.Time.UTC(),
	}
	if err := json.Unmarshal(row.BaselinePrompt, &exp.Baseline); err != nil {
		return Experiment{}, fmt.Errorf("evalstudio: decode prompt experiment %s baseline prompt: %w", row.ID, err)
	}
	if err := json.Unmarshal(row.CandidatePrompt, &exp.Candidate); err != nil {
		return Experiment{}, fmt.Errorf("evalstudio: decode prompt experiment %s candidate prompt: %w", row.ID, err)
	}
	baselineMetrics, err := unmarshalOptionalExperimentJSON[VariantMetrics](row.BaselineMetrics)
	if err != nil {
		return Experiment{}, fmt.Errorf("evalstudio: decode prompt experiment %s baseline metrics: %w", row.ID, err)
	}
	exp.BaselineMetrics = baselineMetrics
	candidateMetrics, err := unmarshalOptionalExperimentJSON[VariantMetrics](row.CandidateMetrics)
	if err != nil {
		return Experiment{}, fmt.Errorf("evalstudio: decode prompt experiment %s candidate metrics: %w", row.ID, err)
	}
	exp.CandidateMetrics = candidateMetrics
	approval, err := unmarshalOptionalExperimentJSON[ExperimentApproval](row.Approval)
	if err != nil {
		return Experiment{}, fmt.Errorf("evalstudio: decode prompt experiment %s approval: %w", row.ID, err)
	}
	exp.Approval = approval
	return exp, nil
}

func marshalOptionalExperimentJSON[T any](value *T) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func unmarshalOptionalExperimentJSON[T any](raw []byte) (*T, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return &value, nil
}
