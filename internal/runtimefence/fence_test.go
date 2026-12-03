package runtimefence_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/runtimefence"
)

func TestNoopServiceAndContextHelpers(t *testing.T) {
	ctx := t.Context()
	svc := runtimefence.NewNoop()

	wsID := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	convID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	tok1, err := svc.Acquire(ctx, wsID, convID, "run-1")
	if err != nil {
		t.Fatalf("noop Acquire 1 failed: %v", err)
	}
	tok2, err := svc.Acquire(ctx, wsID, convID, "run-2")
	if err != nil {
		t.Fatalf("noop Acquire 2 failed: %v", err)
	}
	if !tok1.Valid() || !tok2.Valid() || tok2.GenerationID <= tok1.GenerationID {
		t.Fatalf("expected increasing valid tokens, got tok1=%+v tok2=%+v", tok1, tok2)
	}

	if err := svc.Verify(ctx, tok1); err != nil {
		t.Fatalf("noop Verify failed: %v", err)
	}
	if err := svc.Tombstone(ctx, wsID, convID); err != nil {
		t.Fatalf("noop Tombstone failed: %v", err)
	}

	called := false
	if err := svc.GuardTx(ctx, tok1, func(_ *sqlc.Queries) error {
		called = true
		return nil
	}); err != nil {
		t.Fatalf("noop GuardTx failed: %v", err)
	}
	if !called {
		t.Fatal("noop GuardTx did not invoke callback")
	}

	withCtx := runtimefence.WithContext(ctx, tok2)
	got, ok := runtimefence.FromContext(withCtx)
	if !ok || got.GenerationID != tok2.GenerationID || got.RunID != "run-2" {
		t.Fatalf("FromContext() = (%+v, %v), want tok2", got, ok)
	}
	if _, ok := runtimefence.FromContext(ctx); ok {
		t.Fatal("expected empty context to have no token")
	}

	// Non-noop service rejects invalid token before hitting DB.
	strictSvc := runtimefence.New(nil, nil)
	if err := strictSvc.Verify(ctx, runtimefence.Token{}); !errors.Is(err, runtimefence.ErrFenceMissing) {
		t.Fatalf("Verify(empty token) = %v, want ErrFenceMissing", err)
	}
	if err := strictSvc.GuardTx(ctx, runtimefence.Token{}, nil); !errors.Is(err, runtimefence.ErrFenceMissing) {
		t.Fatalf("GuardTx(empty token) = %v, want ErrFenceMissing", err)
	}
}

func openTestPool(t *testing.T) (*pgxpool.Pool, *sqlc.Queries) {
	t.Helper()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, err := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, err)
		}
		t.Skipf("PostgreSQL unavailable at %s (start local stack with 'make up'): %v", pgAddr, err)
	} else {
		_ = conn.Close()
	}

	ctx := t.Context()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New failed: %v", err)
	}
	t.Cleanup(pool.Close)

	var tableName pgtype.Text
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.adk_runtime_fences')::text").Scan(&tableName); err != nil {
		t.Fatalf("check adk_runtime_fences table: %v", err)
	}
	if !tableName.Valid || tableName.String == "" {
		if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
			t.Fatalf("migrate failed: %v", err)
		}
	}

	return pool, sqlc.New(pool)
}

func setupTestConversation(t *testing.T, pool *pgxpool.Pool, q *sqlc.Queries) (pgtype.UUID, pgtype.UUID) {
	t.Helper()
	ctx := t.Context()

	slug := fmt.Sprintf("rf-test-%s", uuid.NewString()[:8])
	ws, err := q.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
		Slug: slug,
		Name: "Runtime Fence Test Workspace",
	})
	if err != nil {
		t.Fatalf("UpsertWorkspace failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM workspaces WHERE id = $1", ws.ID)
	})

	vis, err := q.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: ws.ID,
		ExternalID:  "vis-" + uuid.NewString()[:8],
		DisplayName: "Fence Tester",
		Metadata:    json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("UpsertVisitor failed: %v", err)
	}

	conv, err := q.CreateConversation(ctx, sqlc.CreateConversationParams{
		WorkspaceID:   ws.ID,
		VisitorID:     vis.ID,
		Status:        "ai_handling",
		VerifiedState: json.RawMessage(`{}`),
		SessionState:  json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("CreateConversation failed: %v", err)
	}

	return ws.ID, conv.ID
}

func TestRuntimeFencePostgresLifecycle(t *testing.T) {
	pool, q := openTestPool(t)
	ctx := t.Context()
	svc := runtimefence.New(pool, q)
	wsID, convID := setupTestConversation(t, pool, q)

	// 0. Verify before Acquire returns ErrFenceMissing.
	if err := svc.Verify(ctx, runtimefence.Token{
		WorkspaceID:    wsID,
		ConversationID: convID,
		GenerationID:   1,
	}); !errors.Is(err, runtimefence.ErrFenceMissing) {
		t.Fatalf("Verify before Acquire = %v, want ErrFenceMissing", err)
	}

	// 1. Acquire -> Verify succeeds.
	tok1, err := svc.Acquire(ctx, wsID, convID, "run-1")
	if err != nil {
		t.Fatalf("Acquire 1 failed: %v", err)
	}
	if tok1.GenerationID != 1 || tok1.RunID != "run-1" {
		t.Fatalf("tok1 = %+v, want generation=1 run=run-1", tok1)
	}
	if err := svc.Verify(ctx, tok1); err != nil {
		t.Fatalf("Verify(tok1) failed: %v", err)
	}

	// 2. GuardTx succeeds and commits persisted message.
	var committedMsgID pgtype.UUID
	err = svc.GuardTx(ctx, tok1, func(qtx *sqlc.Queries) error {
		msg, err := qtx.CreateMessage(ctx, sqlc.CreateMessageParams{
			ConversationID: convID,
			WorkspaceID:    wsID,
			Role:           "assistant",
			SenderID:       "vera-v2",
			Content:        "committed under tok1",
			Metadata:       json.RawMessage(`{}`),
		})
		if err != nil {
			return err
		}
		committedMsgID = msg.ID
		return nil
	})
	if err != nil {
		t.Fatalf("GuardTx(tok1) failed: %v", err)
	}
	if !committedMsgID.Valid {
		t.Fatal("expected committed message ID from GuardTx")
	}

	// 3. Newer Acquire supersedes older token (ErrFenceSuperseded).
	tok2, err := svc.Acquire(ctx, wsID, convID, "run-2")
	if err != nil {
		t.Fatalf("Acquire 2 failed: %v", err)
	}
	if tok2.GenerationID != 2 {
		t.Fatalf("tok2.GenerationID = %d, want 2", tok2.GenerationID)
	}
	if err := svc.Verify(ctx, tok1); !errors.Is(err, runtimefence.ErrFenceSuperseded) {
		t.Fatalf("Verify(stale tok1) = %v, want ErrFenceSuperseded", err)
	}
	if err := svc.Verify(ctx, tok2); err != nil {
		t.Fatalf("Verify(tok2) failed: %v", err)
	}

	// GuardTx with stale tok1 rejects and never executes fn.
	fnRan := false
	err = svc.GuardTx(ctx, tok1, func(_ *sqlc.Queries) error {
		fnRan = true
		return nil
	})
	if !errors.Is(err, runtimefence.ErrFenceSuperseded) {
		t.Fatalf("GuardTx(stale tok1) = %v, want ErrFenceSuperseded", err)
	}
	if fnRan {
		t.Fatal("GuardTx callback must not run when fence is superseded")
	}

	// 4. GuardTx rolls back when fn returns an error.
	sentinelCallbackErr := errors.New("simulated persistence error")
	err = svc.GuardTx(ctx, tok2, func(qtx *sqlc.Queries) error {
		_, err := qtx.CreateMessage(ctx, sqlc.CreateMessageParams{
			ConversationID: convID,
			WorkspaceID:    wsID,
			Role:           "assistant",
			SenderID:       "vera-v2",
			Content:        "must-be-rolled-back",
			Metadata:       json.RawMessage(`{}`),
		})
		if err != nil {
			return err
		}
		return sentinelCallbackErr
	})
	if !errors.Is(err, sentinelCallbackErr) {
		t.Fatalf("GuardTx(callback err) = %v, want %v", err, sentinelCallbackErr)
	}
	var rolledBackCount int
	if err := pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM messages WHERE conversation_id = $1 AND content = 'must-be-rolled-back'",
		convID,
	).Scan(&rolledBackCount); err != nil {
		t.Fatalf("count rolled-back messages: %v", err)
	}
	if rolledBackCount != 0 {
		t.Fatalf("rolledBackCount = %d, want 0 (transaction did not roll back)", rolledBackCount)
	}

	// 5. Advancing context_cleared_at rejects tok2 with ErrContextCleared.
	if _, err := q.SetConversationContextClearedAt(ctx, sqlc.SetConversationContextClearedAtParams{
		ID:          convID,
		WorkspaceID: wsID,
	}); err != nil {
		t.Fatalf("SetConversationContextClearedAt failed: %v", err)
	}
	if err := svc.Verify(ctx, tok2); !errors.Is(err, runtimefence.ErrContextCleared) {
		t.Fatalf("Verify(tok2 after context clear) = %v, want ErrContextCleared", err)
	}
	if err := svc.GuardTx(ctx, tok2, func(_ *sqlc.Queries) error {
		t.Error("GuardTx callback must not run after context clear")
		return nil
	}); !errors.Is(err, runtimefence.ErrContextCleared) {
		t.Fatalf("GuardTx(tok2 after context clear) = %v, want ErrContextCleared", err)
	}

	// Re-acquiring after context clear snapshots the new watermark and passes Verify.
	tok3, err := svc.Acquire(ctx, wsID, convID, "run-3")
	if err != nil {
		t.Fatalf("Acquire 3 failed: %v", err)
	}
	if !tok3.ContextClearedWatermark.Valid {
		t.Fatal("expected tok3 to capture non-null ContextClearedWatermark")
	}
	if err := svc.Verify(ctx, tok3); err != nil {
		t.Fatalf("Verify(tok3) failed: %v", err)
	}

	// 6. Tombstone rejects active token with ErrFenceTombstoned.
	if err := svc.Tombstone(ctx, wsID, convID); err != nil {
		t.Fatalf("Tombstone failed: %v", err)
	}
	if err := svc.Verify(ctx, tok3); !errors.Is(err, runtimefence.ErrFenceTombstoned) {
		t.Fatalf("Verify(tok3 after tombstone) = %v, want ErrFenceTombstoned", err)
	}
	if err := svc.GuardTx(ctx, tok3, func(_ *sqlc.Queries) error {
		t.Error("GuardTx callback must not run after tombstone")
		return nil
	}); !errors.Is(err, runtimefence.ErrFenceTombstoned) {
		t.Fatalf("GuardTx(tok3 after tombstone) = %v, want ErrFenceTombstoned", err)
	}

	// 7. Deleted conversation rejects Acquire, Verify, Tombstone, and GuardTx with ErrConversationDeleted.
	if _, err := pool.Exec(ctx, "DELETE FROM conversations WHERE id = $1 AND workspace_id = $2", convID, wsID); err != nil {
		t.Fatalf("DELETE conversation failed: %v", err)
	}
	if _, err := svc.Acquire(ctx, wsID, convID, "run-4"); !errors.Is(err, runtimefence.ErrConversationDeleted) {
		t.Fatalf("Acquire(deleted conv) = %v, want ErrConversationDeleted", err)
	}
	if err := svc.Verify(ctx, tok3); !errors.Is(err, runtimefence.ErrConversationDeleted) {
		t.Fatalf("Verify(deleted conv) = %v, want ErrConversationDeleted", err)
	}
	if err := svc.GuardTx(ctx, tok3, nil); !errors.Is(err, runtimefence.ErrConversationDeleted) {
		t.Fatalf("GuardTx(deleted conv) = %v, want ErrConversationDeleted", err)
	}
	if err := svc.Tombstone(ctx, wsID, convID); !errors.Is(err, runtimefence.ErrConversationDeleted) {
		t.Fatalf("Tombstone(deleted conv) = %v, want ErrConversationDeleted", err)
	}
}
