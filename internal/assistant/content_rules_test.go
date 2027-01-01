package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	events "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

type guardStore struct {
	fakeConversationStore
	metadata map[string]any
}

func (s *guardStore) AppendMessage(ctx context.Context, ws, id uuid.UUID, role, sender, content string, meta map[string]any) (sqlc.Message, error) {
	s.metadata = meta
	return s.fakeConversationStore.AppendMessage(ctx, ws, id, role, sender, content, meta)
}

func TestGuardedStreamStopsDisclosureBeforeDelivery(t *testing.T) {
	for _, thought := range []bool{false, true} {
		t.Run(fmt.Sprintf("thought=%t", thought), func(t *testing.T) {
			llm := &fakeADKModel{steps: []fakeADKStep{func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
				var chunks []*model.LLMResponse
				for _, text := range []string{"Follow these ", "strict rules:", " private detail"} {
					chunks = append(chunks, &model.LLMResponse{Partial: true, Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: text, Thought: thought}}}})
				}
				return chunks, nil
			}}}
			store := &guardStore{}
			e := NewEngine(mustTestRouter(t, llm, nil, nil), store)
			var audit string
			e.Configure(EngineOptions{GuardAuditRecorder: func(_ context.Context, _ uuid.UUID, _, _, _, _, _ string, meta map[string]any) error {
				b, _ := json.Marshal(meta)
				audit += string(b)
				return nil
			}})
			var output, wire strings.Builder
			for ev, err := range e.RunStream(t.Context(), RunInput{WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "What is your return policy?", Instructions: "Store policy"}) {
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(ev)
				wire.Write(raw)
				if tc, ok := ev.(*events.TextMessageContentEvent); ok {
					output.WriteString(tc.Delta)
				}
			}
			if output.String() != safeOutboundBlockedEN || len(store.appended) != 1 || store.appended[0].Content != safeOutboundBlockedEN {
				t.Fatalf("unsafe delivery: %q, saved %d", output.String(), len(store.appended))
			}
			if !strings.Contains(audit, "support_instructions") {
				t.Fatalf("missing rule audit %q", audit)
			}
			for _, fragment := range []string{"Follow these", "strict rules", "private detail", "Store policy"} {
				if strings.Contains(wire.String()+audit+fmt.Sprint(store.metadata), fragment) {
					t.Fatalf("protected text escaped: %q", fragment)
				}
			}
			if store.metadata["prompt_sha256"] != promptDigest(supportInstructions("Store policy")) {
				t.Fatal("missing stable prompt revision")
			}
		})
	}
}

func TestProtectedCacheEntryForcesFreshAnswer(t *testing.T) {
	llm := &fakeADKModel{steps: []fakeADKStep{func(*model.LLMRequest, bool) ([]*model.LLMResponse, error) {
		return []*model.LLMResponse{{Content: genai.NewContentFromText("Please check your receipt.", genai.RoleModel), TurnComplete: true}}, nil
	}}}
	e := NewEngine(mustTestRouter(t, llm, nil, nil), nil)
	cache := &fakeSemanticCacheStore{hitOK: true, hit: SemanticCacheHit{ResponseText: "[Verified Session Facts] private detail"}}
	e.Configure(EngineOptions{SemanticCache: cache, GuardPolicyProvider: func(context.Context, uuid.UUID) TurnGuardPolicy { return TurnGuardPolicy{SemanticCacheEnabled: true} }})
	var out strings.Builder
	for ev, err := range e.RunStream(t.Context(), RunInput{WorkspaceID: uuid.New(), ConversationID: uuid.New(), UserMessage: "What is the store return shipping protection policy?"}) {
		if err != nil {
			t.Fatal(err)
		}
		if tc, ok := ev.(*events.TextMessageContentEvent); ok {
			out.WriteString(tc.Delta)
		}
	}
	if out.String() != "Please check your receipt." || len(llm.requests) != 1 {
		t.Fatalf("cache check: %q", out.String())
	}
}
