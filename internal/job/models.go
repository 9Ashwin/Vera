// Package job provides a domain-agnostic asynchronous job engine for
// cross-turn support workflows (carrier/settlement watches, scheduled follow-ups,
// and automatic replanning) with strict state transitions, panic isolation,
// per-tick timeouts, and bounded audit logs.
package job

import (
	"errors"
	"time"
)

// Status represents the lifecycle state of an asynchronous job.
type Status string

const (
	StatusRunning   Status = "running"
	StatusPaused    Status = "paused"
	StatusCompleted Status = "completed"
	StatusCanceled  Status = "canceled"
	StatusExpired   Status = "expired"
	StatusFailed    Status = "failed"
)

// IsTerminal reports whether no further transitions are permitted from s.
func (s Status) IsTerminal() bool {
	return s == StatusCompleted || s == StatusCanceled || s == StatusExpired || s == StatusFailed
}

// Action enumerates supported operator/system lifecycle actions.
type Action string

const (
	ActionPause  Action = "pause"
	ActionResume Action = "resume"
	ActionCancel Action = "cancel"
	ActionReplan Action = "replan"
	ActionScan   Action = "scan"
)

var (
	// ErrRevisionConflict means another action superseded a pending scan or edit.
	ErrRevisionConflict = errors.New("job: revision conflict")
	// ErrNotFound is returned when a job ID does not exist.
	ErrNotFound = errors.New("job: not found")
	// ErrInvalidConfig is returned when job creation/update inputs fail validation.
	ErrInvalidConfig = errors.New("job: invalid configuration")
	// ErrInvalidTransition is returned when a lifecycle action is not permitted from the current state.
	ErrInvalidTransition = errors.New("job: invalid state transition")
)

// LogEntry records one chronological event on a job.
type LogEntry struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

// StepStatus represents the execution state of a job checkpoint step.
type StepStatus string

const (
	StepPending    StepStatus = "pending"
	StepInProgress StepStatus = "in_progress"
	StepDone       StepStatus = "done"
	StepFailed     StepStatus = "failed"
	StepSkipped    StepStatus = "skipped"
)

// JobStep is a checkpoint/step tracked on a job for operator visibility.
type JobStep struct {
	Key       string     `json:"key"`
	Label     string     `json:"label"`
	Status    StepStatus `json:"status"`
	Detail    string     `json:"detail,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// Job captures a durable asynchronous support job and its reconciliation metadata.
type Job struct {
	ID                   string         `json:"id"`
	WorkspaceID          string         `json:"workspace_id"`
	ConversationID       string         `json:"conversation_id,omitempty"`
	Kind                 string         `json:"kind"`
	Title                string         `json:"title"`
	Status               Status         `json:"status"`
	Payload              map[string]any `json:"payload,omitempty"`
	CheckIntervalSeconds int            `json:"check_interval_seconds"`
	Deadline             *time.Time     `json:"deadline,omitempty"`
	Revision             int            `json:"revision"`
	PlanVersion          int            `json:"plan_version"`
	ReplanCount          int            `json:"replan_count"`
	LastReplanReason     string         `json:"last_replan_reason,omitempty"`
	LastScanAt           *time.Time     `json:"last_scan_at,omitempty"`
	NextScanAt           *time.Time     `json:"next_scan_at,omitempty"`
	LastError            string         `json:"last_error,omitempty"`
	ResultSummary        string         `json:"result_summary,omitempty"`
	Logs                 []LogEntry     `json:"logs,omitempty"`
	Steps                []JobStep      `json:"steps,omitempty"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
}

// CreateRequest configures a new asynchronous job.
type CreateRequest struct {
	WorkspaceID          string         `json:"workspace_id"`
	ConversationID       string         `json:"conversation_id,omitempty"`
	Kind                 string         `json:"kind"`
	Title                string         `json:"title"`
	Payload              map[string]any `json:"payload,omitempty"`
	CheckIntervalSeconds int            `json:"check_interval_seconds,omitempty"`
	Deadline             *time.Time     `json:"deadline,omitempty"`
	Steps                []JobStep      `json:"steps,omitempty"`
}

// UpdateRequest carries editable job parameters.
type UpdateRequest struct {
	Title                *string        `json:"title,omitempty"`
	Payload              map[string]any `json:"payload,omitempty"`
	CheckIntervalSeconds *int           `json:"check_interval_seconds,omitempty"`
	Deadline             *time.Time     `json:"deadline,omitempty"`
	Steps                *[]JobStep     `json:"steps,omitempty"`
}

// EvalOutcome is returned by an Evaluator on each reconciliation tick.
type EvalOutcome struct {
	Completed    bool
	Failed       bool
	NeedsReplan  bool
	ReplanReason string
	Summary      string
	NextPayload  map[string]any
}

// MutationResult reports the persisted job and whether a replan occurred.
type MutationResult struct {
	Job            Job      `json:"job"`
	ReplanRequired bool     `json:"replan_required,omitzero"`
	ReplanReason   string   `json:"replan_reason,omitempty"`
	ChangedFields  []string `json:"changed_fields,omitempty"`
}
