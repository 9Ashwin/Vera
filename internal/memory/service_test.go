package memory

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeMemoryStore struct {
	mu   sync.Mutex
	rows []sqlc.VisitorMemory
}

func (f *fakeMemoryStore) ListVisitorMemories(_ context.Context, arg sqlc.ListVisitorMemoriesParams) ([]sqlc.VisitorMemory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sqlc.VisitorMemory, 0, len(f.rows))
	for _, r := range f.rows {
		if r.WorkspaceID == arg.WorkspaceID && r.VisitorID == arg.VisitorID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeMemoryStore) CreateVisitorMemory(_ context.Context, arg sqlc.CreateVisitorMemoryParams) (sqlc.VisitorMemory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row := sqlc.VisitorMemory{
		ID:          pgtype.UUID{Bytes: uuid.New(), Valid: true},
		WorkspaceID: arg.WorkspaceID,
		VisitorID:   arg.VisitorID,
		Category:    arg.Category,
		Content:     arg.Content,
		Source:      arg.Source,
		Confidence:  arg.Confidence,
		MemoryKey:   arg.MemoryKey,
		Tier:        arg.Tier,
		ExpiresAt:   arg.ExpiresAt,
	}
	f.rows = append(f.rows, row)
	return row, nil
}

func (f *fakeMemoryStore) UpsertVisitorMemoryByKey(_ context.Context, arg sqlc.UpsertVisitorMemoryByKeyParams) (sqlc.VisitorMemory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rows {
		r := &f.rows[i]
		if r.WorkspaceID == arg.WorkspaceID && r.VisitorID == arg.VisitorID && r.MemoryKey == arg.MemoryKey {
			if arg.Confidence >= r.Confidence {
				r.Category = arg.Category
				r.Content = arg.Content
				r.Source = arg.Source
				r.Confidence = arg.Confidence
				r.Tier = arg.Tier
				r.ExpiresAt = arg.ExpiresAt
			}
			return *r, nil
		}
	}
	row := sqlc.VisitorMemory{
		ID:          pgtype.UUID{Bytes: uuid.New(), Valid: true},
		WorkspaceID: arg.WorkspaceID,
		VisitorID:   arg.VisitorID,
		Category:    arg.Category,
		Content:     arg.Content,
		Source:      arg.Source,
		Confidence:  arg.Confidence,
		MemoryKey:   arg.MemoryKey,
		Tier:        arg.Tier,
		ExpiresAt:   arg.ExpiresAt,
	}
	f.rows = append(f.rows, row)
	return row, nil
}

func (f *fakeMemoryStore) DeleteVisitorMemory(_ context.Context, arg sqlc.DeleteVisitorMemoryParams) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rows {
		if f.rows[i].ID == arg.ID && f.rows[i].WorkspaceID == arg.WorkspaceID {
			f.rows = append(f.rows[:i], f.rows[i+1:]...)
			return 1, nil
		}
	}
	return 0, nil
}

func TestGovernedMemoryConflictResolutionAndConfidenceHierarchy(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	store := &fakeMemoryStore{}
	svc := newServiceWithStore(store, func() time.Time { return now })
	wsID, visID := uuid.New(), uuid.New()

	// 1. Auto-extract initial email then updated email -> same key "email" must overwrite, not duplicate.
	svc.ExtractAndSave(context.Background(), wsID, visID, "请把发票发到 old@example.com")
	svc.ExtractAndSave(context.Background(), wsID, visID, "我换邮箱了，发到 new@example.com")

	rows, err := svc.List(context.Background(), wsID, visID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 1 || !strings.Contains(rows[0].Content, "new@example.com") {
		t.Fatalf("expected keyed overwrite to single updated email, got %+v", rows)
	}

	// 2. Operator pins confirmed email (confidence 1.0); subsequent auto extraction (0.8) must NOT overwrite it.
	_, err = svc.AddGoverned(context.Background(), wsID, visID, AddMemoryInput{
		Category:  "invoice",
		Content:   "常用接收邮箱：verified@company.com",
		Source:    "operator",
		MemoryKey: "email",
		Tier:      TierStable,
	})
	if err != nil {
		t.Fatalf("AddGoverned operator: %v", err)
	}
	svc.ExtractAndSave(context.Background(), wsID, visID, "顺便提一句 typo@example.com")

	rows, _ = svc.List(context.Background(), wsID, visID)
	if len(rows) != 1 || !strings.Contains(rows[0].Content, "verified@company.com") {
		t.Fatalf("operator-confirmed memory should resist lower-confidence auto overwrite, got %+v", rows)
	}
}

func TestGovernedMemoryEphemeralTierAndExpiryFiltering(t *testing.T) {
	current := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	store := &fakeMemoryStore{}
	svc := newServiceWithStore(store, func() time.Time { return current })
	wsID, visID := uuid.New(), uuid.New()

	// Durable preference vs one-off situational urgency.
	svc.ExtractAndSave(context.Background(), wsID, visID, "平时帮我走顺丰送货上门")
	svc.ExtractAndSave(context.Background(), wsID, visID, "这次出差急用，帮我尽快处理")

	cp := svc.NewContextProvider()
	ctx := assistant.WithTurnContext(context.Background(), assistant.TurnContext{
		WorkspaceID: wsID,
		VisitorID:   visID,
	})

	blockNow, err := cp(ctx, "查订单")
	if err != nil {
		t.Fatalf("ContextProvider now: %v", err)
	}
	if !strings.Contains(blockNow, "[服务偏好·长期]") || !strings.Contains(blockNow, "[重点关注·近期临时]") {
		t.Fatalf("expected both stable and ephemeral memories right after capture, got:\n%s", blockNow)
	}

	// Advance clock 8 days -> ephemeral memory expires, stable preference remains intact.
	current = current.Add(8 * 24 * time.Hour)
	blockLater, err := cp(ctx, "查订单")
	if err != nil {
		t.Fatalf("ContextProvider later: %v", err)
	}
	if !strings.Contains(blockLater, "[服务偏好·长期]") {
		t.Fatalf("expected durable shipping preference to remain after 8 days, got:\n%s", blockLater)
	}
	if strings.Contains(blockLater, "出差急用") {
		t.Fatalf("expired ephemeral memory must be filtered out after 8 days, got:\n%s", blockLater)
	}
}
