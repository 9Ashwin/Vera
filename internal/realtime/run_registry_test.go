package realtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRunRegistryCancelAndSupersede(t *testing.T) {
	reg := NewRunRegistry(nil)
	convID := uuid.New()

	t.Run("explicit cancel aborts run context with reason", func(t *testing.T) {
		runCtx, cleanup := reg.Register(context.Background(), convID, "run-1")
		defer cleanup()

		if got := reg.ActiveRunID(context.Background(), convID); got != "run-1" {
			t.Fatalf("expected active run-1, got %q", got)
		}

		canceled, runID := reg.Cancel(context.Background(), convID, "visitor_stopped")
		if !canceled || runID != "run-1" {
			t.Fatalf("expected canceled=true runID=run-1, got (%v, %q)", canceled, runID)
		}

		select {
		case <-runCtx.Done():
		case <-time.After(time.Second):
			t.Fatalf("expected runCtx to be canceled immediately")
		}
		cause := context.Cause(runCtx)
		if !errors.Is(cause, ErrRunCanceled) {
			t.Fatalf("expected ErrRunCanceled, got %v", cause)
		}
		reason, ok := CancelReason(cause)
		if !ok || reason != "visitor_stopped" {
			t.Fatalf("expected reason=visitor_stopped, got (%q, %v)", reason, ok)
		}
	})

	t.Run("new run supersedes previous run on same conversation", func(t *testing.T) {
		ctx1, cleanup1 := reg.Register(context.Background(), convID, "run-a")
		defer cleanup1()

		ctx2, cleanup2 := reg.Register(context.Background(), convID, "run-b")
		defer cleanup2()

		select {
		case <-ctx1.Done():
		case <-time.After(time.Second):
			t.Fatalf("expected run-a to be superseded")
		}
		reason, ok := CancelReason(context.Cause(ctx1))
		if !ok || reason != "superseded" {
			t.Fatalf("expected superseded reason, got (%q, %v)", reason, ok)
		}
		if ctx2.Err() != nil {
			t.Fatalf("expected run-b to remain active")
		}
		cleanup1()
		if got := reg.ActiveRunID(context.Background(), convID); got != "run-b" {
			t.Fatalf("cleanup of old run-a must not clear run-b, got %q", got)
		}
	})

	t.Run("cancel on idle conversation returns false", func(t *testing.T) {
		idleConv := uuid.New()
		canceled, runID := reg.Cancel(context.Background(), idleConv, "visitor_stopped")
		if canceled || runID != "" {
			t.Fatalf("expected (false, ''), got (%v, %q)", canceled, runID)
		}
	})
}
