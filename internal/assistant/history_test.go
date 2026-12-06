package assistant

import (
	"context"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

type stubConvStore struct {
	msgs []sqlc.Message
}

func (s *stubConvStore) ListMessages(_ context.Context, _, _ uuid.UUID) ([]sqlc.Message, error) {
	return s.msgs, nil
}

func (s *stubConvStore) AppendMessage(_ context.Context, _, _ uuid.UUID, role, _, content string, _ map[string]any) (sqlc.Message, error) {
	msg := sqlc.Message{Role: role, Content: content}
	s.msgs = append(s.msgs, msg)
	return msg, nil
}

func TestLoadRecentUserQueriesAndSessionScope(t *testing.T) {
	store := &stubConvStore{
		msgs: []sqlc.Message{
			{Role: "visitor", Content: "我想问一下退货运费险"},
			{Role: "assistant", Content: "退货运费险在签收 7 天内生效。"},
			{Role: "visitor", Content: "顺丰寄回也是赔付吗"},
			{Role: "visitor", Content: "当前最新一轮提问"},
		},
	}

	engine := NewEngine(nil, store)
	wsID, convID := uuid.New(), uuid.New()
	_, latest, recent := engine.loadConversationWindow(t.Context(), wsID, convID, "当前最新一轮提问", false)
	if latest != "顺丰寄回也是赔付吗" || len(recent) != 2 {
		t.Fatalf("loadConversationWindow = (%q, %v), want 2 prior visitor queries", latest, recent)
	}

	uid, sid := resolveADKSessionScope(RunInput{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		BuyerExternalID:    "buyer-1",
		ActiveADKSessionID: "rotated-adk-sess",
	}, convID.String(), "run-fallback")
	if uid != wsID.String()+":buyer-1" || sid != "rotated-adk-sess" {
		t.Fatalf("resolveADKSessionScope = (%q, %q)", uid, sid)
	}
}

func TestClearContextSessionRotationIsolatesHistory(t *testing.T) {
	var seenHistoryLens []int
	primary := &fakeADKModel{
		name: "primary-m",
		steps: []fakeADKStep{
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				seenHistoryLens = append(seenHistoryLens, len(req.Contents))
				return []*model.LLMResponse{{
					Content:      genai.NewContentFromText("已记录旧会话问题。", genai.RoleModel),
					TurnComplete: true,
				}}, nil
			},
			func(req *model.LLMRequest, _ bool) ([]*model.LLMResponse, error) {
				seenHistoryLens = append(seenHistoryLens, len(req.Contents))
				for _, c := range req.Contents {
					for _, p := range c.Parts {
						if p != nil && strings.Contains(p.Text, "OLD-SECRET-TOPIC") {
							t.Fatalf("previous session leaked after ActiveADKSessionID rotation: %q", p.Text)
						}
					}
				}
				return []*model.LLMResponse{{
					Content:      genai.NewContentFromText("全新会话为您服务。", genai.RoleModel),
					TurnComplete: true,
				}}, nil
			},
		},
	}

	router := mustTestRouter(t, primary, nil, nil)
	engine := NewEngine(router, &stubConvStore{})
	engine.Configure(EngineOptions{ADKSessionService: session.InMemoryService()})

	wsID, convID := uuid.New(), uuid.New()
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		ActiveADKSessionID: "sess-1",
		BuyerExternalID:    "buyer-iso",
		UserMessage:        "OLD-SECRET-TOPIC 帮我查旧订单",
	}) {
		if err != nil {
			t.Fatalf("turn 1 RunStream failed: %v", err)
		}
		_ = ev
	}

	var rotatedOut string
	for ev, err := range engine.RunStream(t.Context(), RunInput{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		ActiveADKSessionID: "sess-2",
		BuyerExternalID:    "buyer-iso",
		UserMessage:        "NEW-TOPIC 请问发票怎么开？",
	}) {
		if err != nil {
			t.Fatalf("turn 2 RunStream failed: %v", err)
		}
		if tc, ok := ev.(*aguievents.TextMessageContentEvent); ok {
			rotatedOut += tc.Delta
		}
	}

	if len(seenHistoryLens) != 2 || seenHistoryLens[1] != 1 {
		t.Fatalf("expected rotated ADK session to have clean 1-turn contents, got lens=%v", seenHistoryLens)
	}
	if !strings.Contains(rotatedOut, "全新会话") {
		t.Fatalf("unexpected rotated reply: %q", rotatedOut)
	}
}
