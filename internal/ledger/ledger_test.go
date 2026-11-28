package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type stubUncertainErr struct {
	msg       string
	uncertain bool
}

func (e stubUncertainErr) Error() string            { return e.msg }
func (e stubUncertainErr) IsUncertainOutcome() bool { return e.uncertain }

func TestBuildIdempotencyKey(t *testing.T) {
	convA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	convB := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	key1 := BuildIdempotencyKey(convA, "create_refund", "ORD-10086")
	key2 := BuildIdempotencyKey(convA, "create_refund", "ORD-10086")
	if key1 != key2 {
		t.Fatalf("expected deterministic key, got %q vs %q", key1, key2)
	}

	parts := strings.Split(key1, ":")
	if len(parts) != 3 || parts[0] != "create_refund" || parts[1] != "ORD-10086" || len(parts[2]) != 16 {
		t.Fatalf("unexpected idempotency key format: %q", key1)
	}

	diffConv := BuildIdempotencyKey(convB, "create_refund", "ORD-10086")
	diffTool := BuildIdempotencyKey(convA, "create_return", "ORD-10086")
	diffTarget := BuildIdempotencyKey(convA, "create_refund", "ORD-10087")

	for label, other := range map[string]string{
		"conversation": diffConv,
		"tool":         diffTool,
		"target":       diffTarget,
	} {
		if other == key1 {
			t.Errorf("expected distinct key when %s differs, got collision %q", label, other)
		}
	}

	seen := make(map[string]struct{}, 100)
	for range 100 {
		k := BuildIdempotencyKey(uuid.New(), "create_refund", "ORD-10086")
		if _, dup := seen[k]; dup {
			t.Fatalf("unexpected collision across random conversations: %q", k)
		}
		seen[k] = struct{}{}
	}
}

func TestApprovalConstantsAndThreshold(t *testing.T) {
	if AutonomousRefundLimitCNY != 500.0 {
		t.Fatalf("AutonomousRefundLimitCNY = %v, want 500.0", AutonomousRefundLimitCNY)
	}
	if KindConfirmation != "confirmation" || KindApproval != "approval" {
		t.Fatalf("unexpected approval kinds: %q / %q", KindConfirmation, KindApproval)
	}

	classify := func(amount float64) ApprovalKind {
		if amount > AutonomousRefundLimitCNY {
			return KindApproval
		}
		return KindConfirmation
	}
	if got := classify(199.0); got != KindConfirmation {
		t.Errorf("199.0 -> %q, want %q", got, KindConfirmation)
	}
	if got := classify(500.0); got != KindConfirmation {
		t.Errorf("500.0 boundary -> %q, want %q", got, KindConfirmation)
	}
	if got := classify(500.01); got != KindApproval {
		t.Errorf("500.01 -> %q, want %q", got, KindApproval)
	}
}

func TestUncertainErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"direct uncertain", stubUncertainErr{msg: "timeout after commit", uncertain: true}, true},
		{"wrapped uncertain", fmt.Errorf("commerce call: %w", stubUncertainErr{msg: "504", uncertain: true}), true},
		{"explicit non-uncertain", stubUncertainErr{msg: "validation failed", uncertain: false}, false},
		{"plain error", errors.New("connection refused"), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ue, ok := errors.AsType[UncertainError](tc.err)
			got := ok && ue.IsUncertainOutcome()
			if got != tc.want {
				t.Fatalf("uncertain=%v, want %v for %v", got, tc.want, tc.err)
			}
		})
	}

	wrapped := fmt.Errorf("%w (idempotency_key=k1)", ErrUncertainExecution)
	if !errors.Is(wrapped, ErrUncertainExecution) {
		t.Fatalf("expected wrapped ErrUncertainExecution to match via errors.Is")
	}
}

func TestDecisionOutcomeJSON(t *testing.T) {
	normal := DecisionOutcome{
		ExecutionResult: json.RawMessage(`{"refund_id":"RF-1"}`),
	}
	b, err := json.Marshal(normal)
	if err != nil {
		t.Fatalf("marshal normal outcome: %v", err)
	}
	if strings.Contains(string(b), `"uncertain"`) {
		t.Fatalf("expected uncertain=false to be omitted, got %s", b)
	}
	if !strings.Contains(string(b), `"RF-1"`) {
		t.Fatalf("expected execution_result in JSON, got %s", b)
	}

	uncertain := DecisionOutcome{
		Uncertain:    true,
		ErrorMessage: ErrUncertainExecution.Error(),
	}
	ub, err := json.Marshal(uncertain)
	if err != nil {
		t.Fatalf("marshal uncertain outcome: %v", err)
	}
	if !strings.Contains(string(ub), `"uncertain":true`) {
		t.Fatalf("expected uncertain=true in JSON, got %s", ub)
	}
}

type memLedgerStore struct {
	mu          sync.Mutex
	byKey       map[string]sqlc.ToolExecution
	byID        map[uuid.UUID]string
	updateErr   error
	lastUpdCtx  error
	updateCount atomic.Int32
}

func newMemLedgerStore() *memLedgerStore {
	return &memLedgerStore{
		byKey: make(map[string]sqlc.ToolExecution),
		byID:  make(map[uuid.UUID]string),
	}
}

func (m *memLedgerStore) compositeKey(ws pgtype.UUID, key string) string {
	return uuid.UUID(ws.Bytes).String() + "|" + key
}

func (m *memLedgerStore) ClaimToolExecution(_ context.Context, arg sqlc.ClaimToolExecutionParams) (sqlc.ToolExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ck := m.compositeKey(arg.WorkspaceID, arg.IdempotencyKey)
	if _, exists := m.byKey[ck]; exists {
		return sqlc.ToolExecution{}, pgx.ErrNoRows
	}
	id := uuid.New()
	rec := sqlc.ToolExecution{
		ID:             pgtype.UUID{Bytes: id, Valid: true},
		WorkspaceID:    arg.WorkspaceID,
		ConversationID: arg.ConversationID,
		ToolCallID:     arg.ToolCallID,
		IdempotencyKey: arg.IdempotencyKey,
		ToolName:       arg.ToolName,
		Arguments:      arg.Arguments,
		Status:         "pending",
		Result:         []byte(`{}`),
	}
	m.byKey[ck] = rec
	m.byID[id] = ck
	return rec, nil
}

func (m *memLedgerStore) GetToolExecutionByIdempotencyKey(_ context.Context, arg sqlc.GetToolExecutionByIdempotencyKeyParams) (sqlc.ToolExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.byKey[m.compositeKey(arg.WorkspaceID, arg.IdempotencyKey)]
	if !ok {
		return sqlc.ToolExecution{}, pgx.ErrNoRows
	}
	return rec, nil
}

func (m *memLedgerStore) UpdateToolExecution(ctx context.Context, arg sqlc.UpdateToolExecutionParams) (sqlc.ToolExecution, error) {
	m.updateCount.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastUpdCtx = ctx.Err()
	if m.updateErr != nil {
		return sqlc.ToolExecution{}, m.updateErr
	}
	id := uuid.UUID(arg.ID.Bytes)
	ck, ok := m.byID[id]
	if !ok {
		return sqlc.ToolExecution{}, pgx.ErrNoRows
	}
	rec := m.byKey[ck]
	rec.Status = arg.Status
	rec.Result = arg.Result
	rec.ErrorMessage = arg.ErrorMessage
	m.byKey[ck] = rec
	return rec, nil
}

func (m *memLedgerStore) ListToolExecutionsByConversation(_ context.Context, _ sqlc.ListToolExecutionsByConversationParams) ([]sqlc.ToolExecution, error) {
	return nil, nil
}

func TestExecuteIdempotentConcurrentClaimAtMostOnce(t *testing.T) {
	store := newMemLedgerStore()
	svc := newServiceWithStore(store)

	wsID := uuid.New()
	convID := uuid.New()
	key := BuildIdempotencyKey(convID, "create_refund", "ORD-10086")

	var execCount atomic.Int32
	fnEntered := make(chan struct{})
	releaseFn := make(chan struct{})

	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	results := make(chan json.RawMessage, workers)

	// Start barrier so all 20 goroutines race simultaneously.
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			raw, err := svc.ExecuteIdempotent(t.Context(), WriteRequest{
				WorkspaceID:    wsID,
				ConversationID: convID,
				ToolCallID:     fmt.Sprintf("call-%d", idx),
				IdempotencyKey: key,
				ToolName:       "create_refund",
				Arguments:      map[string]any{"order_id": "ORD-10086"},
			}, func(_ context.Context) (any, error) {
				if execCount.Add(1) == 1 {
					close(fnEntered)
				}
				<-releaseFn
				return map[string]any{"refund_id": "RF-10086"}, nil
			})
			if err != nil {
				errs <- err
				return
			}
			results <- raw
		}(i)
	}

	close(start)
	<-fnEntered
	close(releaseFn)
	wg.Wait()
	close(errs)
	close(results)

	if got := execCount.Load(); got != 1 {
		t.Fatalf("fn executed %d times under 20 concurrent callers, want exactly 1", got)
	}

	var succeeded, uncertain int
	for raw := range results {
		if !strings.Contains(string(raw), "RF-10086") {
			t.Fatalf("unexpected cached result: %s", raw)
		}
		succeeded++
	}
	for err := range errs {
		if !errors.Is(err, ErrUncertainExecution) {
			t.Fatalf("expected ErrUncertainExecution for in-flight duplicate, got: %v", err)
		}
		uncertain++
	}
	if succeeded < 1 || succeeded+uncertain != workers {
		t.Fatalf("unexpected outcome split: succeeded=%d uncertain=%d total=%d", succeeded, uncertain, workers)
	}

	// Subsequent retry after completion MUST hit cached result without re-running fn.
	cached, err := svc.ExecuteIdempotent(t.Context(), WriteRequest{
		WorkspaceID:    wsID,
		ConversationID: convID,
		ToolCallID:     "call-retry",
		IdempotencyKey: key,
		ToolName:       "create_refund",
	}, func(_ context.Context) (any, error) {
		execCount.Add(1)
		return nil, errors.New("must not run")
	})
	if err != nil {
		t.Fatalf("post-success replay failed: %v", err)
	}
	if !strings.Contains(string(cached), "RF-10086") || execCount.Load() != 1 {
		t.Fatalf("expected cached result with execCount=1, got %s (execCount=%d)", cached, execCount.Load())
	}
}

func TestExecuteIdempotentCanceledContextStillPersistsStatus(t *testing.T) {
	store := newMemLedgerStore()
	svc := newServiceWithStore(store)

	wsID := uuid.New()
	convID := uuid.New()
	key := BuildIdempotencyKey(convID, "create_refund", "ORD-CANCEL")

	ctx, cancel := context.WithCancel(t.Context())
	_, err := svc.ExecuteIdempotent(ctx, WriteRequest{
		WorkspaceID:    wsID,
		ConversationID: convID,
		ToolCallID:     "call-cancel",
		IdempotencyKey: key,
		ToolName:       "create_refund",
	}, func(_ context.Context) (any, error) {
		cancel() // simulate caller cancel / deadline hit mid-call
		return nil, stubUncertainErr{msg: "timeout after commit", uncertain: true}
	})
	if !errors.Is(err, ErrUncertainExecution) {
		t.Fatalf("expected ErrUncertainExecution, got: %v", err)
	}
	if store.lastUpdCtx != nil {
		t.Fatalf("expected detached write-back ctx to be non-canceled, got ctx.Err()=%v", store.lastUpdCtx)
	}
	rec, getErr := store.GetToolExecutionByIdempotencyKey(t.Context(), sqlc.GetToolExecutionByIdempotencyKeyParams{
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		IdempotencyKey: key,
	})
	if getErr != nil || rec.Status != "uncertain" {
		t.Fatalf("expected persisted status=uncertain (not stuck pending), got status=%q err=%v", rec.Status, getErr)
	}
}

func TestExecuteIdempotentSurfacesWritebackError(t *testing.T) {
	store := newMemLedgerStore()
	dbBoom := errors.New("pg connection reset")
	store.updateErr = dbBoom
	svc := newServiceWithStore(store)

	origErr := errors.New("upstream 400 invalid order")
	_, err := svc.ExecuteIdempotent(t.Context(), WriteRequest{
		WorkspaceID:    uuid.New(),
		ConversationID: uuid.New(),
		ToolCallID:     "call-writeback-err",
		IdempotencyKey: "create_refund:ORD-ERR:12345678",
		ToolName:       "create_refund",
	}, func(_ context.Context) (any, error) {
		return nil, origErr
	})
	if !errors.Is(err, origErr) || !errors.Is(err, dbBoom) {
		t.Fatalf("expected returned error to wrap both execution and writeback errors, got: %v", err)
	}
}

func TestExecuteIdempotentMarshalFailureMarksUncertain(t *testing.T) {
	store := newMemLedgerStore()
	svc := newServiceWithStore(store)

	wsID := uuid.New()
	key := "create_refund:ORD-NAN:12345678"
	_, err := svc.ExecuteIdempotent(t.Context(), WriteRequest{
		WorkspaceID:    wsID,
		ConversationID: uuid.New(),
		ToolCallID:     "call-nan",
		IdempotencyKey: key,
		ToolName:       "create_refund",
	}, func(_ context.Context) (any, error) {
		return map[string]any{"bad": math.NaN()}, nil
	})
	if !errors.Is(err, ErrUncertainExecution) {
		t.Fatalf("expected ErrUncertainExecution after post-exec marshal failure, got: %v", err)
	}
	rec, getErr := store.GetToolExecutionByIdempotencyKey(t.Context(), sqlc.GetToolExecutionByIdempotencyKeyParams{
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		IdempotencyKey: key,
	})
	if getErr != nil || rec.Status != "uncertain" {
		t.Fatalf("expected status=uncertain (not stuck pending), got status=%q err=%v", rec.Status, getErr)
	}
}
