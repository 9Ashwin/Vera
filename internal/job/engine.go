package job

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultCheckIntervalSeconds = 30
	minCheckIntervalSeconds     = 5
	maxCheckIntervalSeconds     = 3600
	defaultEvalTimeout          = 15 * time.Second
	maxLogsPerJob               = 50
)

// Evaluator inspects a running job and returns its reconciliation outcome.
type Evaluator func(ctx context.Context, j Job) (EvalOutcome, error)

// Notifier is invoked when a job transitions to a terminal completion/failure/expiry state.
type Notifier func(ctx context.Context, j Job) error

// Config controls polling cadence, per-tick timeout, and interval bounds for Engine.
type Config struct {
	DefaultCheckIntervalSeconds int
	MinCheckIntervalSeconds     int
	PollInterval                time.Duration
	EvalTimeout                 time.Duration
}

// Engine manages job lifecycle transitions, periodic reconciliation, and automatic replanning.
type Engine struct {
	cfg       Config
	store     Store
	evaluator Evaluator
	notifier  Notifier

	mu     sync.Mutex
	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewEngine constructs an asynchronous job Engine.
func NewEngine(cfg Config, store Store, evaluator Evaluator, notifier Notifier) *Engine {
	if cfg.DefaultCheckIntervalSeconds <= 0 {
		cfg.DefaultCheckIntervalSeconds = defaultCheckIntervalSeconds
	}
	if cfg.MinCheckIntervalSeconds <= 0 {
		cfg.MinCheckIntervalSeconds = minCheckIntervalSeconds
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.EvalTimeout <= 0 {
		cfg.EvalTimeout = defaultEvalTimeout
	}
	if store == nil {
		store = NewMemoryStore()
	}
	return &Engine{
		cfg:       cfg,
		store:     store,
		evaluator: evaluator,
		notifier:  notifier,
	}
}

// Start launches the background reconciliation loop until Stop or ctx cancellation.
func (e *Engine) Start(ctx context.Context) {
	e.mu.Lock()
	if e.stopCh != nil {
		e.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	e.stopCh = stopCh
	defer e.mu.Unlock()

	e.wg.Go(func() {
		// Recover persisted running jobs immediately after a process restart.
		e.ReconcileDue(ctx)
		ticker := time.NewTicker(e.cfg.PollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case <-ticker.C:
				e.ReconcileDue(ctx)
			}
		}
	})
}

// Stop terminates background reconciliation and waits for in-flight ticks to finish.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	ch := e.stopCh
	e.stopCh = nil
	if ch != nil {
		close(ch)
	}
	e.wg.Wait()
}

// Create validates inputs, initializes a running job, performs an initial scan, and persists it.
func (e *Engine) Create(ctx context.Context, req CreateRequest) (Job, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" || len([]rune(title)) > 120 {
		return Job{}, fmt.Errorf("%w: title must be 1..120 runes", ErrInvalidConfig)
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		return Job{}, fmt.Errorf("%w: kind is required", ErrInvalidConfig)
	}
	interval := req.CheckIntervalSeconds
	if interval == 0 {
		interval = e.cfg.DefaultCheckIntervalSeconds
	}
	if interval < e.cfg.MinCheckIntervalSeconds || interval > maxCheckIntervalSeconds {
		return Job{}, fmt.Errorf("%w: check_interval_seconds must be %d..%d", ErrInvalidConfig, e.cfg.MinCheckIntervalSeconds, maxCheckIntervalSeconds)
	}
	steps, err := normalizeSteps(req.Steps)
	if err != nil {
		return Job{}, err
	}

	now := time.Now().UTC()
	for i := range steps {
		stamp := now
		steps[i].UpdatedAt = &stamp
	}
	j := Job{
		ID:                   "job_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:12],
		WorkspaceID:          strings.TrimSpace(req.WorkspaceID),
		ConversationID:       strings.TrimSpace(req.ConversationID),
		Kind:                 kind,
		Title:                title,
		Status:               StatusRunning,
		Payload:              maps.Clone(req.Payload),
		CheckIntervalSeconds: interval,
		Deadline:             req.Deadline,
		Steps:                steps,
		Revision:             1,
		PlanVersion:          1,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	appendLog(&j, "created", fmt.Sprintf("job created (%s)", kind), now)
	e.reconcileJob(ctx, &j, now)
	saved, err := e.store.Create(ctx, j)
	if err == nil {
		e.notifyTerminal(ctx, saved)
	}
	return saved, err
}

// Get fetches a job by ID.
func (e *Engine) Get(ctx context.Context, id string) (Job, error) {
	return e.store.Get(ctx, id)
}

// List returns jobs for workspaceID (or all jobs when empty).
func (e *Engine) List(ctx context.Context, workspaceID string) ([]Job, error) {
	return e.store.List(ctx, workspaceID)
}

// Update modifies editable fields of a non-terminal job and triggers replanning when payload changes.
func (e *Engine) Update(ctx context.Context, id string, req UpdateRequest) (MutationResult, error) {
	j, err := e.store.Get(ctx, id)
	if err != nil {
		return MutationResult{}, err
	}
	if j.Status.IsTerminal() {
		return MutationResult{}, fmt.Errorf("%w: cannot edit terminal job (%s)", ErrInvalidTransition, j.Status)
	}

	now := time.Now().UTC()
	changed := make([]string, 0, 5)
	var stepLogs []stepLogEntry
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" || len([]rune(trimmed)) > 120 {
			return MutationResult{}, fmt.Errorf("%w: invalid title", ErrInvalidConfig)
		}
		if trimmed != j.Title {
			j.Title = trimmed
			changed = append(changed, "title")
		}
	}
	replan := false
	if req.Payload != nil {
		j.Payload = maps.Clone(req.Payload)
		changed = append(changed, "payload")
		replan = true
	}
	if req.CheckIntervalSeconds != nil {
		iv := *req.CheckIntervalSeconds
		if iv < e.cfg.MinCheckIntervalSeconds || iv > maxCheckIntervalSeconds {
			return MutationResult{}, fmt.Errorf("%w: invalid check_interval_seconds", ErrInvalidConfig)
		}
		if iv != j.CheckIntervalSeconds {
			j.CheckIntervalSeconds = iv
			changed = append(changed, "check_interval_seconds")
		}
	}
	if req.Deadline != nil {
		j.Deadline = new(*req.Deadline)
		changed = append(changed, "deadline")
	}
	if req.Steps != nil {
		normalized, err := normalizeSteps(*req.Steps)
		if err != nil {
			return MutationResult{}, err
		}
		updated, logs, stepChanged := applyStepUpdate(j.Steps, normalized, now)
		if stepChanged {
			j.Steps = updated
			changed = append(changed, "steps")
			stepLogs = logs
		}
	}
	if len(changed) == 0 {
		return MutationResult{Job: j}, nil
	}

	appendLog(&j, "updated", "updated fields: "+strings.Join(changed, ", "), now)
	for _, entry := range stepLogs {
		kind := entry.kind
		if kind == "" {
			kind = "step"
		}
		appendLog(&j, kind, entry.message, now)
	}

	var reason string
	if replan {
		reason = "payload changed; replanned"
		j.PlanVersion++
		j.ReplanCount++
		j.LastReplanReason = reason
		appendLog(&j, "replan", reason, now)
	}
	if j.Status == StatusRunning {
		e.reconcileJob(ctx, &j, now)
	}
	j.UpdatedAt = now
	saved, err := e.save(ctx, j)
	return MutationResult{
		Job:            saved,
		ReplanRequired: replan,
		ReplanReason:   reason,
		ChangedFields:  changed,
	}, err
}

// PerformAction applies pause, resume, cancel, replan, or scan with strict state checks.
func (e *Engine) PerformAction(ctx context.Context, id string, action Action) (MutationResult, error) {
	j, err := e.store.Get(ctx, id)
	if err != nil {
		return MutationResult{}, err
	}
	now := time.Now().UTC()
	replan := false
	var reason string

	switch action {
	case ActionPause:
		if j.Status != StatusRunning {
			return MutationResult{}, fmt.Errorf("%w: pause requires running status", ErrInvalidTransition)
		}
		j.Status = StatusPaused
		j.NextScanAt = nil
		appendLog(&j, "action", "paused", now)
	case ActionResume:
		if j.Status != StatusPaused {
			return MutationResult{}, fmt.Errorf("%w: resume requires paused status", ErrInvalidTransition)
		}
		j.Status = StatusRunning
		appendLog(&j, "action", "resumed", now)
		e.reconcileJob(ctx, &j, now)
	case ActionCancel:
		if j.Status.IsTerminal() {
			return MutationResult{}, fmt.Errorf("%w: cannot cancel terminal job", ErrInvalidTransition)
		}
		j.Status = StatusCanceled
		j.NextScanAt = nil
		appendLog(&j, "action", "canceled", now)
	case ActionReplan:
		if j.Status.IsTerminal() {
			return MutationResult{}, fmt.Errorf("%w: cannot replan terminal job", ErrInvalidTransition)
		}
		replan = true
		reason = "manual replan requested"
		j.PlanVersion++
		j.ReplanCount++
		j.LastReplanReason = reason
		appendLog(&j, "replan", reason, now)
		if j.Status == StatusRunning {
			e.reconcileJob(ctx, &j, now)
		}
	case ActionScan:
		if j.Status != StatusRunning {
			return MutationResult{}, fmt.Errorf("%w: scan requires running status", ErrInvalidTransition)
		}
		appendLog(&j, "scan", "manual scan requested", now)
		e.reconcileJob(ctx, &j, now)
	default:
		return MutationResult{}, fmt.Errorf("%w: unsupported action %q", ErrInvalidConfig, action)
	}

	j.UpdatedAt = now
	saved, err := e.save(ctx, j)
	return MutationResult{
		Job:            saved,
		ReplanRequired: replan,
		ReplanReason:   reason,
	}, err
}

// ReconcileDue scans all running jobs whose NextScanAt has elapsed.
func (e *Engine) ReconcileDue(ctx context.Context) {
	jobs, err := e.store.List(ctx, "")
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for i := range jobs {
		j := &jobs[i]
		if j.Status != StatusRunning {
			continue
		}
		if j.NextScanAt != nil && now.Before(*j.NextScanAt) {
			continue
		}
		e.reconcileJob(ctx, j, now)
		j.UpdatedAt = now
		_, _ = e.save(ctx, *j)
	}
}

func (e *Engine) reconcileJob(ctx context.Context, j *Job, now time.Time) {
	if j.Status != StatusRunning {
		return
	}
	j.LastScanAt = new(now)

	if j.Deadline != nil && !now.Before(*j.Deadline) {
		j.Status = StatusExpired
		j.NextScanAt = nil
		appendLog(j, "expired", "deadline reached", now)
		return
	}

	if e.evaluator == nil {
		j.NextScanAt = new(now.Add(time.Duration(j.CheckIntervalSeconds) * time.Second))
		return
	}

	evalCtx, cancel := context.WithTimeout(ctx, e.cfg.EvalTimeout)
	start := time.Now()
	outcome, err := e.runEvaluatorSafely(evalCtx, *j)
	cancel()
	if err != nil {
		j.LastError = err.Error()
		appendLog(j, "error", "evaluation error: "+err.Error(), now)
		slog.WarnContext(ctx, "job reconciliation failed",
			"job_id", j.ID,
			"kind", j.Kind,
			"duration_ms", time.Since(start).Milliseconds(),
			"error", err.Error(),
		)
		j.NextScanAt = new(now.Add(time.Duration(j.CheckIntervalSeconds) * time.Second))
		return
	}
	j.LastError = ""
	if outcome.NextPayload != nil {
		j.Payload = maps.Clone(outcome.NextPayload)
	}
	if outcome.NeedsReplan {
		j.PlanVersion++
		j.ReplanCount++
		j.LastReplanReason = outcome.ReplanReason
		appendLog(j, "replan", outcome.ReplanReason, now)
	}
	if outcome.Completed {
		j.Status = StatusCompleted
		j.ResultSummary = outcome.Summary
		j.NextScanAt = nil
		appendLog(j, "completed", outcome.Summary, now)
		return
	}
	if outcome.Failed {
		j.Status = StatusFailed
		j.ResultSummary = outcome.Summary
		j.NextScanAt = nil
		appendLog(j, "failed", outcome.Summary, now)
		return
	}
	j.NextScanAt = new(now.Add(time.Duration(j.CheckIntervalSeconds) * time.Second))
}

func (e *Engine) runEvaluatorSafely(ctx context.Context, j Job) (outcome EvalOutcome, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("evaluator panic: %v", r)
		}
	}()
	return e.evaluator(ctx, j)
}

func (e *Engine) save(ctx context.Context, j Job) (Job, error) {
	saved, err := e.store.Update(ctx, j)
	if err == nil {
		e.notifyTerminal(ctx, saved)
	}
	return saved, err
}

func (e *Engine) notifyTerminal(ctx context.Context, j Job) {
	if e.notifier == nil || !j.Status.IsTerminal() || j.Status == StatusCanceled {
		return
	}
	_ = e.notifier(ctx, j)
}

func appendLog(j *Job, kind, msg string, at time.Time) {
	j.Logs = append(j.Logs, LogEntry{
		ID:      "log_" + strings.ReplaceAll(uuid.New().String(), "-", "")[:10],
		At:      at,
		Kind:    kind,
		Message: msg,
	})
	if len(j.Logs) > maxLogsPerJob {
		j.Logs = j.Logs[len(j.Logs)-maxLogsPerJob:]
	}
}
