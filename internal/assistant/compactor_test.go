package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type memCompactionStore struct {
	mu  sync.Mutex
	cps map[uuid.UUID]CompactionCheckpoint
}

func newMemCompactionStore() *memCompactionStore {
	return &memCompactionStore{cps: make(map[uuid.UUID]CompactionCheckpoint)}
}

func (s *memCompactionStore) GetCompactionCheckpoint(_ context.Context, _, convID uuid.UUID) (*CompactionCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.cps[convID]
	if !ok {
		return nil, nil
	}
	cpCopy := cp
	return &cpCopy, nil
}

func (s *memCompactionStore) UpsertCompactionCheckpoint(_ context.Context, cp CompactionCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cps[cp.ConversationID] = cp
	return nil
}

func (s *memCompactionStore) DeleteCompactionCheckpoint(_ context.Context, _, convID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cps, convID)
	return nil
}

func buildTestMessages(base time.Time, count int) []sqlc.Message {
	msgs := make([]sqlc.Message, 0, count+1)
	for i := range count {
		role := "visitor"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, sqlc.Message{
			Role:      role,
			Content:   fmt.Sprintf("turn %d details about order ORD-%04d", i, i),
			CreatedAt: pgtype.Timestamptz{Time: base.Add(time.Duration(i) * time.Second), Valid: true},
		})
	}
	// Trailing active visitor turn (excluded when loading prior history).
	msgs = append(msgs, sqlc.Message{
		Role:      "visitor",
		Content:   "latest visitor follow-up",
		CreatedAt: pgtype.Timestamptz{Time: base.Add(time.Duration(count) * time.Second), Valid: true},
	})
	return msgs
}

func TestCompactor_BelowThresholdZeroLLMCalls(t *testing.T) {
	fastCalls := 0
	fast := &fakeADKModel{
		name: "fast",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				fastCalls++
				return []*model.LLMResponse{{Content: genai.NewContentFromText("unused", genai.RoleModel), TurnComplete: true}}, nil
			},
		},
	}
	router := mustTestRouter(t, &fakeADKModel{name: "primary"}, fast, nil)
	convStore := &stubConvStore{msgs: buildTestMessages(time.Now().UTC().Add(-time.Minute), 12)}
	cpStore := newMemCompactionStore()

	e := NewEngine(router, convStore)
	e.Configure(EngineOptions{CompactionStore: cpStore})

	contents, err := e.loadConversationHistoryWithCompaction(context.Background(), RunInput{
		WorkspaceID:    uuid.New(),
		ConversationID: uuid.New(),
	})
	if err != nil {
		t.Fatalf("loadConversationHistoryWithCompaction: %v", err)
	}
	if len(contents) != 12 {
		t.Fatalf("expected 12 raw contents below threshold, got %d", len(contents))
	}
	if fastCalls != 0 {
		t.Fatalf("expected 0 FastModel compaction calls below threshold, got %d", fastCalls)
	}
}

func TestCompactor_PersistsCheckpointAndReusesOnNextTurn(t *testing.T) {
	fastCalls := 0
	fast := &fakeADKModel{
		name: "fast",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				fastCalls++
				return []*model.LLMResponse{{
					Content:      genai.NewContentFromText("- Verified order ORD-0001 and replacement approval.", genai.RoleModel),
					TurnComplete: true,
				}}, nil
			},
		},
	}
	router := mustTestRouter(t, &fakeADKModel{name: "primary"}, fast, nil)
	base := time.Now().UTC().Add(-5 * time.Minute)
	convStore := &stubConvStore{msgs: buildTestMessages(base, 24)}
	cpStore := newMemCompactionStore()
	wsID, convID := uuid.New(), uuid.New()

	e := NewEngine(router, convStore)
	e.Configure(EngineOptions{CompactionStore: cpStore})

	// Turn 1: 24 projected msgs (> 20) triggers 1 FastModel compaction, persists checkpoint covering 14 oldest & keeps 10 tail.
	contents1, err := e.loadConversationHistoryWithCompaction(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
	})
	if err != nil {
		t.Fatalf("Turn 1 compaction: %v", err)
	}
	if fastCalls != 1 {
		t.Fatalf("expected 1 compaction call, got %d", fastCalls)
	}
	if len(contents1) != compactionKeepRecent+1 {
		t.Fatalf("expected summary + %d recent turns = %d, got %d", compactionKeepRecent, compactionKeepRecent+1, len(contents1))
	}
	if !strings.Contains(contents1[0].Parts[0].Text, "Verified order ORD-0001") {
		t.Fatalf("expected checkpoint summary first, got %q", contents1[0].Parts[0].Text)
	}

	// Turn 2: add 2 more messages (uncovered count = 12 <= 20) -> reuses persisted checkpoint with 0 FastModel calls.
	convStore.msgs = append(convStore.msgs,
		sqlc.Message{Role: "assistant", Content: "follow-up answer", CreatedAt: pgtype.Timestamptz{Time: base.Add(30 * time.Second), Valid: true}},
		sqlc.Message{Role: "visitor", Content: "newest prompt", CreatedAt: pgtype.Timestamptz{Time: base.Add(31 * time.Second), Valid: true}},
	)
	contents2, err := e.loadConversationHistoryWithCompaction(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
	})
	if err != nil {
		t.Fatalf("Turn 2 compaction: %v", err)
	}
	if fastCalls != 1 {
		t.Fatalf("expected checkpoint reuse without extra FastModel calls, got %d", fastCalls)
	}
	if len(contents2) != 13 { // 1 summary + 10 previous tail + 2 uncovered (1 trailing visitor excluded -> 11 + 1 = 12? wait 10 + previous trailing visitor + assistant = 12 + summary = 13)
		t.Fatalf("expected summary + 12 uncovered turns = 13, got %d", len(contents2))
	}
}

func TestCompactor_GracefulFallbackAndBarrierAndInternalIsolation(t *testing.T) {
	fast := &fakeADKModel{
		name: "fast",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return nil, errors.New("upstream error")
			},
		},
	}
	router := mustTestRouter(t, &fakeADKModel{name: "primary"}, fast, nil)
	base := time.Now().UTC().Add(-10 * time.Minute)
	msgs := buildTestMessages(base, 22)
	// Inject an internal note that must never enter compacted summaries or history.
	msgs = append(msgs[:5], append([]sqlc.Message{{
		Role:      "operator",
		Content:   "INTERNAL-COMPACT-SECRET",
		Metadata:  mustMeta(map[string]any{"visibility": "internal"}),
		CreatedAt: pgtype.Timestamptz{Time: base.Add(4500 * time.Millisecond), Valid: true},
	}}, msgs[5:]...)...)

	convStore := &stubConvStore{msgs: msgs}
	cpStore := newMemCompactionStore()
	wsID, convID := uuid.New(), uuid.New()

	e := NewEngine(router, convStore)
	e.Configure(EngineOptions{CompactionStore: cpStore})

	contents, err := e.loadConversationHistoryWithCompaction(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
	})
	if err != nil {
		t.Fatalf("expected graceful fallback archive when FastModel errors, got %v", err)
	}
	cp := cpStore.cps[convID]
	if !cp.Degraded {
		t.Fatalf("expected Degraded=true checkpoint after FastModel error")
	}
	if strings.Contains(cp.Summary, "INTERNAL-COMPACT-SECRET") || len(contents) == 0 {
		t.Fatalf("internal note leaked or empty contents on degraded compaction")
	}

	// Adding a context_cleared barrier invalidates prior checkpoint completely.
	convStore.msgs = append(convStore.msgs,
		sqlc.Message{
			Role:      "system",
			Content:   "上下文已重置",
			Metadata:  mustMeta(map[string]any{"event": "context_cleared"}),
			CreatedAt: pgtype.Timestamptz{Time: base.Add(time.Minute), Valid: true},
		},
		sqlc.Message{
			Role:      "visitor",
			Content:   "fresh topic after clear",
			CreatedAt: pgtype.Timestamptz{Time: base.Add(61 * time.Second), Valid: true},
		},
		sqlc.Message{
			Role:      "assistant",
			Content:   "fresh reply",
			CreatedAt: pgtype.Timestamptz{Time: base.Add(62 * time.Second), Valid: true},
		},
		sqlc.Message{
			Role:      "visitor",
			Content:   "current question",
			CreatedAt: pgtype.Timestamptz{Time: base.Add(63 * time.Second), Valid: true},
		},
	)
	postClear, err := e.loadConversationHistoryWithCompaction(context.Background(), RunInput{
		WorkspaceID:    wsID,
		ConversationID: convID,
	})
	if err != nil {
		t.Fatalf("post clear compaction: %v", err)
	}
	if len(postClear) != 2 {
		t.Fatalf("expected stale checkpoint invalidated across context_cleared barrier, got %d items", len(postClear))
	}
}
