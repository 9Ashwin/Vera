package evalstudio

import (
	"context"
	"encoding/json"
	"iter"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type snapshotReplayLLM struct{}

func (s *snapshotReplayLLM) Name() string                     { return "snapshot-replay-llm" }
func (s *snapshotReplayLLM) Capabilities() model.Capabilities { return model.Capabilities{} }

func (s *snapshotReplayLLM) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for _, c := range req.Contents {
			if c == nil {
				continue
			}
			for _, p := range c.Parts {
				if p != nil && p.FunctionResponse != nil && p.FunctionResponse.Name == "query_order" {
					b, _ := json.Marshal(p.FunctionResponse.Response)
					yield(&model.LLMResponse{
						Content:      genai.NewContentFromText("resp="+string(b), genai.RoleModel),
						TurnComplete: true,
					}, nil)
					return
				}
			}
		}
		yield(&model.LLMResponse{
			Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
				FunctionCall: &genai.FunctionCall{
					ID:   "call-order",
					Name: "query_order",
					Args: map[string]any{"order_id": "ORD-SNAP-1"},
				},
			}}},
			TurnComplete: true,
		}, nil)
	}
}

func newSnapshotReplayService(t *testing.T, tool assistant.Tool) *Service {
	t.Helper()
	router, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{Primary: &snapshotReplayLLM{}})
	if err != nil {
		t.Fatal(err)
	}
	eng := assistant.NewEngine(router, nil)
	eng.RegisterTool(tool)
	return NewService(nil, nil, eng)
}

func TestReplaySnapshotKeepsEvidenceStableAfterLiveChange(t *testing.T) {
	var liveStatus atomic.Value
	liveStatus.Store("delivered")
	var liveCalls atomic.Int32

	orderTool := assistant.MustNewTool("query_order", "Read order details", func(_ context.Context, in struct {
		OrderID string `json:"order_id"`
	}) (map[string]any, error) {
		liveCalls.Add(1)
		return map[string]any{"order_id": in.OrderID, "status": liveStatus.Load().(string)}, nil
	})
	svc := newSnapshotReplayService(t, orderTool)
	msgs := []sqlc.Message{
		{Role: "visitor", Content: "Check ORD-SNAP-1"},
		{Role: "assistant", Content: "Old reply"},
	}
	snap := newReplaySnapshot(nil)

	first, err := svc.replayOverMessagesWithSnapshot(context.Background(), uuid.New(), uuid.New(), "buyer", nil, nil, nil, msgs, ReplayRequest{ConversationID: uuid.New()}, snap)
	if err != nil {
		t.Fatalf("first replay: %v", err)
	}
	if len(first.Turns) != 1 || !strings.Contains(first.Turns[0].ReplayAssistant, "delivered") {
		t.Fatalf("first replay output: %+v", first.Turns)
	}
	if first.SnapshotEntries != 1 || first.SnapshotHash == "" || liveCalls.Load() != 1 {
		t.Fatalf("first snapshot metadata: entries=%d hash=%q live=%d", first.SnapshotEntries, first.SnapshotHash, liveCalls.Load())
	}

	// Live order data changes after the snapshot was frozen.
	liveStatus.Store("refunded")
	second, err := svc.replayOverMessagesWithSnapshot(context.Background(), uuid.New(), uuid.New(), "buyer", nil, nil, nil, msgs, ReplayRequest{ConversationID: uuid.New()}, snap)
	if err != nil {
		t.Fatalf("second replay: %v", err)
	}
	if len(second.Turns) != 1 || !strings.Contains(second.Turns[0].ReplayAssistant, "delivered") {
		t.Fatalf("second replay drifted: %+v", second.Turns)
	}
	if liveCalls.Load() != 1 || second.SnapshotEntries != 1 || second.SnapshotHash != first.SnapshotHash {
		t.Fatalf("snapshot was not reused: live=%d entries=%d hash=%q", liveCalls.Load(), second.SnapshotEntries, second.SnapshotHash)
	}

	// A fresh snapshot observes the new live state, proving the live tool actually changed.
	fresh, err := svc.replayOverMessages(context.Background(), uuid.New(), uuid.New(), "buyer", nil, nil, nil, msgs, ReplayRequest{ConversationID: uuid.New()})
	if err != nil {
		t.Fatalf("fresh replay: %v", err)
	}
	if len(fresh.Turns) != 1 || !strings.Contains(fresh.Turns[0].ReplayAssistant, "refunded") || liveCalls.Load() != 2 {
		t.Fatalf("fresh replay should read live state: %+v live=%d", fresh.Turns, liveCalls.Load())
	}
}

func TestReplaySnapshotCanonicalArgsAndReset(t *testing.T) {
	if got, want := replaySnapshotKey("query_order", json.RawMessage(`{"b":2,"a":1}`)), replaySnapshotKey("query_order", json.RawMessage(`{"a":1,"b":2}`)); got != want {
		t.Fatalf("args not canonicalized: %q != %q", got, want)
	}
	snap := newReplaySnapshot(nil)
	var calls atomic.Int32
	tool := assistant.MustNewTool("probe", "read", func(context.Context, struct{}) (map[string]any, error) {
		return map[string]any{"n": float64(calls.Add(1))}, nil
	})
	wrapped := wrapSnapshotReadTool(tool, snap)
	first, err := wrapped.Execute(t.Context(), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := wrapped.Execute(t.Context(), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if first.(map[string]any)["n"] != float64(1) || second.(map[string]any)["n"] != float64(1) || calls.Load() != 1 {
		t.Fatalf("snapshot wrapper did not reuse evidence: first=%v second=%v calls=%d", first, second, calls.Load())
	}
	if !snap.isDirty() || snap.count() != 1 {
		t.Fatalf("snapshot state: dirty=%v count=%d", snap.isDirty(), snap.count())
	}
	// decode/marshal roundtrip preserves entries for durable persistence.
	restored := decodeReplaySnapshot(snap.marshal())
	if restored.digest() != snap.digest() || restored.count() != 1 {
		t.Fatalf("snapshot roundtrip mismatch")
	}
	snap.reset()
	if snap.count() != 0 || !snap.isDirty() {
		t.Fatalf("reset failed: count=%d dirty=%v", snap.count(), snap.isDirty())
	}
}
