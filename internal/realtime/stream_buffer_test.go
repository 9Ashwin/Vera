package realtime_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestBroker_StreamBuffer_AppendAndOffsetResume(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6380"
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer rdb.Close()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("redis unavailable at %s: %v", addr, err)
	}

	broker := realtime.NewBroker(rdb)
	convID := uuid.New()
	runID := "run-" + uuid.NewString()[:8]

	if err := broker.StartStreamRun(ctx, convID, runID); err != nil {
		t.Fatalf("StartStreamRun: %v", err)
	}

	latest, active, err := broker.GetLatestStreamRun(ctx, convID)
	if err != nil || latest != runID || !active {
		t.Fatalf("expected active latest run %s, got (%s, active=%v, err=%v)", runID, latest, active, err)
	}

	e1, _ := json.Marshal(map[string]any{"type": "RUN_STARTED", "runId": runID})
	e2, _ := json.Marshal(map[string]any{"type": "TEXT_MESSAGE_CONTENT", "delta": "Hello "})
	e3, _ := json.Marshal(map[string]any{"type": "TEXT_MESSAGE_CONTENT", "delta": "world!"})

	off1, err := broker.AppendStreamEvent(ctx, convID, runID, e1)
	if err != nil || off1 != 1 {
		t.Fatalf("expected offset 1, got (%d, %v)", off1, err)
	}
	_, _ = broker.AppendStreamEvent(ctx, convID, runID, e2)
	off3, err := broker.AppendStreamEvent(ctx, convID, runID, e3)
	if err != nil || off3 != 3 {
		t.Fatalf("expected offset 3, got (%d, %v)", off3, err)
	}

	// Simulate reconnect from Last-Event-ID=1 (misses events 2 and 3).
	missed, nextOff, stillActive, err := broker.GetStreamEvents(ctx, convID, runID, 1)
	if err != nil {
		t.Fatalf("GetStreamEvents: %v", err)
	}
	if len(missed) != 2 || nextOff != 3 || !stillActive {
		t.Fatalf("expected 2 missed events, nextOff=3, active=true; got (%d, %d, %v)", len(missed), nextOff, stillActive)
	}

	if err := broker.FinishStreamRun(ctx, convID, runID); err != nil {
		t.Fatalf("FinishStreamRun: %v", err)
	}

	// After FinishStreamRun, events remain replayable while active becomes false.
	all, nextOff2, activeAfter, err := broker.GetStreamEvents(ctx, convID, runID, 0)
	if err != nil {
		t.Fatalf("GetStreamEvents after finish: %v", err)
	}
	if len(all) != 3 || nextOff2 != 3 || activeAfter {
		t.Fatalf("expected 3 buffered events and active=false after finish; got (%d, %d, %v)", len(all), nextOff2, activeAfter)
	}
}
