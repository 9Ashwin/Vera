package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

type stubConvStore struct {
	msgs []sqlc.Message
}

func (s *stubConvStore) ListMessages(_ context.Context, _, _ uuid.UUID) ([]sqlc.Message, error) {
	return s.msgs, nil
}

func (s *stubConvStore) AppendMessage(_ context.Context, _, _ uuid.UUID, _, _, _ string, _ map[string]any) (sqlc.Message, error) {
	return sqlc.Message{}, nil
}

func mustMeta(m map[string]any) []byte {
	b, _ := json.Marshal(m)
	return b
}

func TestLoadConversationHistory_ContextClearBarrierAndInternalNotes(t *testing.T) {
	store := &stubConvStore{
		msgs: []sqlc.Message{
			{Role: "visitor", Content: "OLD-SECRET-TOPIC 帮我查旧订单"},
			{Role: "assistant", Content: "OLD-REPLY 已查到旧订单"},
			{Role: "system", Content: "上下文已重置", Metadata: mustMeta(map[string]any{"event": "context_cleared"})},
			{Role: "visitor", Content: "NEW-TOPIC 请问发票怎么开？"},
			{Role: "system", Content: "INTERNAL-SECRET 内部备注", Metadata: mustMeta(map[string]any{"visibility": "internal"})},
			{Role: "assistant", Content: "NEW-REPLY 可以申请电子发票"},
			{Role: "visitor", Content: "当前最新一轮提问"},
		},
	}

	engine := NewEngine(nil, store)
	got, err := engine.loadConversationHistoryWithCompaction(t.Context(), RunInput{
		WorkspaceID:    uuid.New(),
		ConversationID: uuid.New(),
	})
	if err != nil {
		t.Fatalf("loadConversationHistoryWithCompaction failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected exactly 2 messages after barrier & internal note filter, got %d", len(got))
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal history: %v", err)
	}
	joined := string(raw)
	if strings.Contains(joined, "OLD-SECRET-TOPIC") || strings.Contains(joined, "OLD-REPLY") {
		t.Fatalf("messages prior to context_cleared barrier leaked into history: %s", joined)
	}
	if strings.Contains(joined, "INTERNAL-SECRET") {
		t.Fatalf("internal note leaked into history: %s", joined)
	}
	if !strings.Contains(joined, "NEW-TOPIC") || !strings.Contains(joined, "NEW-REPLY") {
		t.Fatalf("expected post-barrier messages preserved, got: %s", joined)
	}
}
