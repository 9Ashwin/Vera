package realtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/coord"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// ErrRunCanceled indicates an active AI turn was explicitly canceled or superseded.
var ErrRunCanceled = errors.New("ai run canceled")

// RunCancelError wraps ErrRunCanceled with a machine-readable cancellation reason.
type RunCancelError struct {
	Reason string
}

func (e *RunCancelError) Error() string {
	if e.Reason == "" {
		return ErrRunCanceled.Error()
	}
	return fmt.Sprintf("%s: %s", ErrRunCanceled.Error(), e.Reason)
}

func (e *RunCancelError) Unwrap() error { return ErrRunCanceled }

// CancelReason extracts the cancellation reason if cause wraps ErrRunCanceled.
func CancelReason(cause error) (string, bool) {
	if ce, ok := errors.AsType[*RunCancelError](cause); ok {
		return cmp.Or(ce.Reason, "canceled"), true
	}
	if errors.Is(cause, ErrRunCanceled) {
		return "canceled", true
	}
	return "", false
}

const activeRunTTL = 15 * time.Minute

func runActiveKey(convID uuid.UUID) string  { return "vera:run:active:" + convID.String() }
func runCancelChan(convID uuid.UUID) string { return "vera:run:cancel:" + convID.String() }

type activeLocalRun struct {
	runID  string
	cancel context.CancelCauseFunc
}

type cancelSignalPayload struct {
	RunID  string `json:"run_id,omitempty"`
	Reason string `json:"reason"`
}

// RunRegistry tracks in-flight AI runs per conversation and supports immediate local and
// cross-instance cancellation via Redis Pub/Sub (e.g., visitor Stop button or human handoff).
type RunRegistry struct {
	rdb   *redis.Client
	mu    sync.Mutex
	local map[uuid.UUID]activeLocalRun
}

// NewRunRegistry constructs a RunRegistry. Passing nil rdb enables single-process mode (useful in unit tests).
func NewRunRegistry(rdb *redis.Client) *RunRegistry {
	return &RunRegistry{
		rdb:   rdb,
		local: make(map[uuid.UUID]activeLocalRun),
	}
}

// Register binds runID to convID, superseding any existing local run on the same conversation.
// Callers MUST invoke the returned cleanup function when the run finishes.
func (r *RunRegistry) Register(parent context.Context, convID uuid.UUID, runID string) (context.Context, func()) {
	runCtx, cancel := context.WithCancelCause(parent)

	r.mu.Lock()
	if prev, ok := r.local[convID]; ok && prev.runID != runID {
		prev.cancel(&RunCancelError{Reason: "superseded"})
	}
	r.local[convID] = activeLocalRun{runID: runID, cancel: cancel}
	r.mu.Unlock()

	var stopSub context.CancelFunc
	var subDone chan struct{}

	if r.rdb != nil {
		_ = r.rdb.Set(context.Background(), runActiveKey(convID), runID, activeRunTTL).Err()

		var subCtx context.Context
		subCtx, stopSub = context.WithCancel(context.Background())
		subDone = make(chan struct{})
		ps := r.rdb.Subscribe(subCtx, runCancelChan(convID))

		go func() {
			defer close(subDone)
			defer func() { _ = ps.Close() }()
			ch := ps.Channel()
			for {
				select {
				case <-subCtx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					var sig cancelSignalPayload
					if err := json.Unmarshal([]byte(msg.Payload), &sig); err != nil {
						continue
					}
					if sig.RunID == "" || sig.RunID == runID {
						cancel(&RunCancelError{Reason: cmp.Or(sig.Reason, "canceled")})
						return
					}
				}
			}
		}()
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			if stopSub != nil {
				stopSub()
			}
			if subDone != nil {
				<-subDone
			}
			cancel(nil)

			r.mu.Lock()
			if cur, ok := r.local[convID]; ok && cur.runID == runID {
				delete(r.local, convID)
			}
			r.mu.Unlock()

			if r.rdb != nil {
				ctx, c := context.WithTimeout(context.Background(), 2*time.Second)
				defer c()
				_, _ = coord.ReleaseLock(ctx, r.rdb, runActiveKey(convID), runID)
			}
		})
	}
	return runCtx, cleanup
}

// Cancel aborts any active AI run for convID locally and broadcasts a Redis cancel signal for peer instances.
func (r *RunRegistry) Cancel(ctx context.Context, convID uuid.UUID, reason string) (bool, string) {
	reason = cmp.Or(reason, "visitor_stopped")

	r.mu.Lock()
	entry, foundLocal := r.local[convID]
	r.mu.Unlock()

	activeRunID := ""
	canceled := false
	if foundLocal {
		activeRunID = entry.runID
		entry.cancel(&RunCancelError{Reason: reason})
		canceled = true
	}

	if r.rdb != nil {
		if activeRunID == "" {
			if val, err := r.rdb.Get(ctx, runActiveKey(convID)).Result(); err == nil && val != "" {
				activeRunID = val
				canceled = true
			}
		}
		if canceled && activeRunID != "" {
			if payload, err := json.Marshal(cancelSignalPayload{RunID: activeRunID, Reason: reason}); err == nil {
				_ = r.rdb.Publish(ctx, runCancelChan(convID), payload).Err()
			}
		}
	}
	return canceled, activeRunID
}

// ActiveRunID returns the currently registered runID for convID, or "" if idle.
func (r *RunRegistry) ActiveRunID(ctx context.Context, convID uuid.UUID) string {
	r.mu.Lock()
	if entry, ok := r.local[convID]; ok {
		r.mu.Unlock()
		return entry.runID
	}
	r.mu.Unlock()

	if r.rdb != nil {
		if val, err := r.rdb.Get(ctx, runActiveKey(convID)).Result(); err == nil {
			return val
		}
	}
	return ""
}
