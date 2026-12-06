package assistant

import (
	"context"
	"strings"
	"testing"

	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestIsCacheEligibleQuery(t *testing.T) {
	t.Parallel()

	cases := []struct {
		query string
		want  bool
	}{
		{"7天无理由退货条件是什么", true},
		{"What is the store return shipping protection policy?", true},
		{"电子发票一般多久开具", true},
		{"ORD-20260401001 发货了吗", false},
		{"我的订单什么时候退款", false},
		{"联系13812345678", false},
		{"hi", false},
		{"Track my parcel SF1234567890", false},
	}

	for _, tc := range cases {
		if got := IsCacheEligibleQuery(tc.query); got != tc.want {
			t.Fatalf("IsCacheEligibleQuery(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}

type fakeSemanticCacheStore struct {
	hit        SemanticCacheHit
	hitOK      bool
	stored     bool
	storedText string
	storedGen  int
	storedProf string
}

func (f *fakeSemanticCacheStore) Lookup(_ context.Context, _ uuid.UUID, _ string, _ int, _ string) (SemanticCacheHit, bool) {
	return f.hit, f.hitOK
}

func (f *fakeSemanticCacheStore) Store(_ context.Context, _ uuid.UUID, profileSlug string, kbGen int, _, response string, _ []map[string]any) error {
	f.stored = true
	f.storedText = response
	f.storedGen = kbGen
	f.storedProf = profileSlug
	return nil
}

func TestEngineRunStream_SemanticCacheHitReappliesGuardrailsAndSkipsLLM(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()
	primary := &fakeADKModel{name: "should-not-invoke"}
	eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)

	cache := &fakeSemanticCacheStore{
		hitOK: true,
		hit: SemanticCacheHit{
			EntryID:      uuid.NewString(),
			ResponseText: "7天无理由支持退货，客服电话13812345678。",
			Citations: []map[string]any{
				{"doc_id": uuid.NewString(), "title": "7天无理由政策"},
			},
			Exact: true,
		},
	}
	var observed RunOutcome
	eng.Configure(EngineOptions{
		SemanticCache: cache,
		GuardPolicyProvider: func(_ context.Context, _ uuid.UUID) TurnGuardPolicy {
			return TurnGuardPolicy{
				PIIMaskingEnabled:    true,
				SemanticCacheEnabled: true,
				KBGeneration:         3,
			}
		},
		Observer: func(_ context.Context, _ RunInput, out RunOutcome) {
			observed = out
		},
	})

	var text strings.Builder
	var sawCitations bool
	for ev, err := range eng.RunStream(context.Background(), RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		AgentProfileSlug: "policy_specialist",
		UserMessage:      "7天无理由退货条件是什么",
	}) {
		if err != nil {
			t.Fatalf("RunStream error: %v", err)
		}
		switch e := ev.(type) {
		case *aguievents.TextMessageContentEvent:
			text.WriteString(e.Delta)
		case *aguievents.CustomEvent:
			if e.Name == "CITATIONS" {
				sawCitations = true
			}
		}
	}

	if len(primary.requests) != 0 {
		t.Fatalf("expected 0 LLM calls on cache hit, got %d", len(primary.requests))
	}
	if !observed.CacheHit || observed.ModelName != "semantic_cache" {
		t.Fatalf("expected CacheHit=true outcome, got %+v", observed)
	}
	if !sawCitations {
		t.Fatal("expected CITATIONS event on cache hit")
	}
	if strings.Contains(text.String(), "13812345678") || !strings.Contains(text.String(), "138****5678") {
		t.Fatalf("cache hit must re-apply outbound PII masking, got %q", text.String())
	}
}

func TestEngineRunStream_SemanticCacheStoresEligibleCitedAnswer(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()
	primary := &fakeADKModel{
		name: "cache-store-llm",
		steps: []fakeADKStep{
			func(_ *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				return []*model.LLMResponse{{
					Content:      &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "自签收起7天内商品完好可申请无理由退货。"}}},
					TurnComplete: true,
				}}, nil
			},
		},
	}

	eng := NewEngine(mustTestRouter(t, primary, nil, nil), nil)
	cache := &fakeSemanticCacheStore{}
	eng.Configure(EngineOptions{
		SemanticCache: cache,
		GuardPolicyProvider: func(_ context.Context, _ uuid.UUID) TurnGuardPolicy {
			return TurnGuardPolicy{
				SemanticCacheEnabled: true,
				KBGeneration:         5,
			}
		},
	})
	eng.RegisterContextProvider(func(ctx context.Context, _ string) (string, error) {
		if tc, ok := TurnContextFrom(ctx); ok && tc.RecordCitations != nil {
			tc.RecordCitations([]map[string]any{
				{"doc_id": uuid.NewString(), "title": "7天无理由退货规则"},
			})
		}
		return "Official policy: 7-day return window.", nil
	})

	for _, err := range eng.RunStream(context.Background(), RunInput{
		WorkspaceID:      wsID,
		ConversationID:   convID,
		AgentProfileSlug: "general_support",
		UserMessage:      "7天无理由退货条件是什么",
	}) {
		if err != nil {
			t.Fatalf("RunStream error: %v", err)
		}
	}

	if !cache.stored || cache.storedGen != 5 || cache.storedProf != "general_support" {
		t.Fatalf("expected answer to be stored in semantic cache at gen=5/profile=general_support, got %+v", cache)
	}
}
