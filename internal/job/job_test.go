package job

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestEngine_LifecycleReplanAndCompletion(t *testing.T) {
	t.Parallel()

	var evalCalls atomic.Int32
	var notified atomic.Int32

	eng := NewEngine(
		Config{DefaultCheckIntervalSeconds: 10, MinCheckIntervalSeconds: 5},
		NewMemoryStore(),
		func(_ context.Context, _ Job) (EvalOutcome, error) {
			n := evalCalls.Add(1)
			if n == 2 {
				return EvalOutcome{NeedsReplan: true, ReplanReason: "carrier rerouted"}, nil
			}
			if n >= 3 {
				return EvalOutcome{Completed: true, Summary: "parcel delivered"}, nil
			}
			return EvalOutcome{}, nil
		},
		func(_ context.Context, _ Job) error {
			notified.Add(1)
			return nil
		},
	)

	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "logistics_watch",
		Title:       "Watch parcel ORD-10086",
		Payload:     map[string]any{"order_id": "ORD-10086"},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if j.Status != StatusRunning || j.PlanVersion != 1 {
		t.Fatalf("unexpected initial job: %+v", j)
	}

	// Pause -> Resume triggers scan #2 (NeedsReplan).
	paused, err := eng.PerformAction(t.Context(), j.ID, ActionPause)
	if err != nil || paused.Job.Status != StatusPaused {
		t.Fatalf("pause failed: res=%+v err=%v", paused, err)
	}
	resumed, err := eng.PerformAction(t.Context(), j.ID, ActionResume)
	if err != nil || resumed.Job.Status != StatusRunning || resumed.Job.ReplanCount != 1 || resumed.Job.PlanVersion != 2 {
		t.Fatalf("resume failed: res=%+v err=%v", resumed, err)
	}

	// Scan #3 completes job and fires notifier.
	done, err := eng.PerformAction(t.Context(), j.ID, ActionScan)
	if err != nil || done.Job.Status != StatusCompleted || done.Job.ResultSummary != "parcel delivered" {
		t.Fatalf("scan completion failed: res=%+v err=%v", done, err)
	}
	if notified.Load() != 1 {
		t.Fatalf("notified = %d, want 1", notified.Load())
	}
	foundScanLog := false
	for _, entry := range done.Job.Logs {
		if entry.Kind == "scan" && entry.Message == "manual scan requested" {
			foundScanLog = true
			break
		}
	}
	if !foundScanLog {
		t.Fatalf("expected manual scan log entry, got %+v", done.Job.Logs)
	}

	// Terminal job rejects further actions and edits.
	if _, err := eng.PerformAction(t.Context(), j.ID, ActionCancel); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("cancel on terminal err = %v, want ErrInvalidTransition", err)
	}
	if _, err := eng.Update(t.Context(), j.ID, UpdateRequest{Title: new("edited")}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("update on terminal err = %v, want ErrInvalidTransition", err)
	}
}

func TestEngine_DeadlineExpiration(t *testing.T) {
	t.Parallel()

	past := time.Now().UTC().Add(-time.Minute)
	eng := NewEngine(Config{}, NewMemoryStore(), nil, nil)
	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "sla_watch",
		Title:       "Expired follow-up",
		Deadline:    &past,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if j.Status != StatusExpired {
		t.Fatalf("status = %s, want %s", j.Status, StatusExpired)
	}
}

func TestEngine_RecoversEvaluatorPanic(t *testing.T) {
	t.Parallel()

	eng := NewEngine(Config{}, NewMemoryStore(), func(_ context.Context, _ Job) (EvalOutcome, error) {
		panic("boom")
	}, nil)

	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "panic_guard",
		Title:       "Panic isolation check",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if j.Status != StatusRunning || j.LastError == "" {
		t.Fatalf("expected running job with recovered error, got status=%s err=%q", j.Status, j.LastError)
	}
}

func TestCancelSupersedesInFlightScan(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var notified atomic.Bool
	eng := NewEngine(Config{}, nil, func(_ context.Context, j Job) (EvalOutcome, error) {
		if j.Revision == 1 && j.NextScanAt == nil {
			return EvalOutcome{}, nil
		}
		close(started)
		<-release
		return EvalOutcome{Completed: true}, nil
	}, func(context.Context, Job) error { notified.Store(true); return nil })
	j, err := eng.Create(t.Context(), CreateRequest{Kind: "followup", Title: "Follow up"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := eng.PerformAction(t.Context(), j.ID, ActionScan); done <- err }()
	<-started
	_, err = eng.PerformAction(t.Context(), j.ID, ActionCancel)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("expected stale scan rejection, got %v", err)
	}
	saved, err := eng.Get(t.Context(), j.ID)
	if err != nil || saved.Status != StatusCanceled || notified.Load() {
		t.Fatalf("stale completion after cancellation: %+v %v", saved, err)
	}
}
