package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type scopedRecallConvStore struct {
	msgs map[uuid.UUID][]sqlc.Message
}

func (s *scopedRecallConvStore) ListMessages(_ context.Context, _, convID uuid.UUID) ([]sqlc.Message, error) {
	return s.msgs[convID], nil
}

func (s *scopedRecallConvStore) AppendMessage(_ context.Context, wsID, convID uuid.UUID, role, senderType, content string, _ map[string]any) (sqlc.Message, error) {
	m := sqlc.Message{
		ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		Role:           role,
		SenderID:       senderType,
		Content:        content,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	s.msgs[convID] = append(s.msgs[convID], m)
	return m, nil
}

func TestBuildConversationCompactionSnapshotAndProtectedState(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	msgs := make([]sqlc.Message, 0, 10)
	for i := range 10 {
		role := "visitor"
		content := fmt.Sprintf("咨询订单 ORD-100%02d 的发票与退款进度，实付 ¥%d", i+1, 199+i)
		if i%2 == 1 {
			role = "assistant"
			content = fmt.Sprintf("已核验 ORD-100%02d，当前符合 7 天无理由政策。", i+1)
		}
		msgs = append(msgs, sqlc.Message{
			Role:      role,
			Content:   content,
			CreatedAt: pgtype.Timestamptz{Time: now.Add(time.Duration(i) * time.Minute), Valid: true},
		})
	}

	snap := BuildConversationCompactionSnapshot(msgs, 6, 8, 2400)
	if !snap.Triggered {
		t.Fatalf("expected compaction snapshot to trigger for 10 messages")
	}
	if len(snap.Archived) != 4 {
		t.Fatalf("archived count = %d, want 4", len(snap.Archived))
	}
	if snap.Archived[0].MsgID != "m_0001" {
		t.Fatalf("first msg_id = %q, want m_0001", snap.Archived[0].MsgID)
	}
	joinedEntities := strings.Join(snap.Archived[0].Entities, ",")
	if !strings.Contains(joinedEntities, "ORD-10001") || !strings.Contains(joinedEntities, "invoice") {
		t.Fatalf("expected ORD-10001 and invoice in entities, got %q", joinedEntities)
	}
	block := snap.FormatInstructionBlock()
	if !strings.Contains(block, "recall_conversation_detail") || !strings.Contains(block, "m_0004") {
		t.Fatalf("instruction block missing recall guidance: %s", block)
	}

	protected := FormatProtectedSessionStateBlock(
		"buyer-alice",
		[]string{"ORD-10001"},
		"Budget <= 500",
		[]PendingApprovalFact{{ApprovalID: "ap-1", Kind: "approval", ToolName: "create_refund", Summary: "ORD-10001 ¥680"}},
	)
	for _, want := range []string{"buyer-alice", "ORD-10001", "Budget <= 500", "create_refund", "approval"} {
		if !strings.Contains(protected, want) {
			t.Errorf("protected block missing %q: %s", want, protected)
		}
	}
}

func TestRecallConversationDetailScoped(t *testing.T) {
	wsID := uuid.New()
	convA := uuid.New()
	convB := uuid.New()
	store := &scopedRecallConvStore{
		msgs: map[uuid.UUID][]sqlc.Message{
			convA: {
				{Role: "visitor", Content: "我想查 ORD-50001 拆单包裹"},
				{Role: "assistant", Content: "ORD-50001 包含顺丰与京东两个包裹"},
				{Role: "visitor", Content: "第二个包裹还没收到"},
			},
			convB: {
				{Role: "visitor", Content: "SECRET_OTHER_CONVERSATION_DATA"},
			},
		},
	}

	engine := NewEngine(nil, store)
	RegisterRecallTool(engine)
	if len(engine.BaseTools()) != 1 || engine.BaseTools()[0].Name() != "recall_conversation_detail" {
		t.Fatalf("expected recall_conversation_detail tool registered")
	}
	recallTool := engine.BaseTools()[0]
	ctx := WithTurnContext(t.Context(), TurnContext{
		WorkspaceID:    wsID,
		ConversationID: convA,
		ConvStore:      store,
	})

	listRaw, err := recallTool.Execute(ctx, json.RawMessage(`{"msg_id":"list"}`))
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	listBytes, _ := json.Marshal(listRaw)
	listOut := string(listBytes)
	if !strings.Contains(listOut, "m_0001") || strings.Contains(listOut, "SECRET_OTHER_CONVERSATION_DATA") {
		t.Fatalf("unexpected list output: %s", listOut)
	}

	detailRaw, err := recallTool.Execute(ctx, json.RawMessage(`{"msg_id":"m_0002","range_around":1}`))
	if err != nil {
		t.Fatalf("detail failed: %v", err)
	}
	detailBytes, _ := json.Marshal(detailRaw)
	detailOut := string(detailBytes)
	for _, want := range []string{"m_0001", "m_0002", "m_0003", "ORD-50001"} {
		if !strings.Contains(detailOut, want) {
			t.Errorf("detail output missing %q: %s", want, detailOut)
		}
	}
	if strings.Contains(detailOut, "SECRET_OTHER_CONVERSATION_DATA") {
		t.Fatalf("cross-conversation leak detected: %s", detailOut)
	}

	oobRaw, err := recallTool.Execute(ctx, json.RawMessage(`{"msg_id":"m_0099"}`))
	if err != nil {
		t.Fatalf("oob failed: %v", err)
	}
	oobBytes, _ := json.Marshal(oobRaw)
	oobOut := string(oobBytes)
	if !strings.Contains(oobOut, `"found":false`) {
		t.Fatalf("expected found:false for out-of-range msg_id, got %s", oobOut)
	}
}
