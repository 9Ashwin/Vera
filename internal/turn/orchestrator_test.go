package turn

import (
	"context"
	"iter"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/opspro"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeConvStore struct {
	conv           sqlc.Conversation
	msgs           []sqlc.Message
	getErr         error
	appendErr      error
	appendedCount  int
	lastContent    string
	lastMetadata   map[string]any
	getCalledCount int
}

func (f *fakeConvStore) Get(_ context.Context, _, _ uuid.UUID) (sqlc.Conversation, error) {
	f.getCalledCount++
	if f.getErr != nil {
		return sqlc.Conversation{}, f.getErr
	}
	return f.conv, nil
}

func (f *fakeConvStore) ListMessages(_ context.Context, _, _ uuid.UUID) ([]sqlc.Message, error) {
	return f.msgs, nil
}

func (f *fakeConvStore) AppendMessage(_ context.Context, _, _ uuid.UUID, _, _, content string, metadata map[string]any) (sqlc.Message, error) {
	if f.appendErr != nil {
		return sqlc.Message{}, f.appendErr
	}
	f.appendedCount++
	f.lastContent = content
	f.lastMetadata = metadata
	return sqlc.Message{
		ID:        pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Content:   content,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}, nil
}

type fakeHandoffEscalator struct {
	calls     int
	lastInput handoff.EscalateInput
	pkg       sqlc.HandoffPackage
	err       error
}

func (f *fakeHandoffEscalator) Escalate(_ context.Context, in handoff.EscalateInput) (sqlc.HandoffPackage, error) {
	f.calls++
	f.lastInput = in
	if f.err != nil {
		return sqlc.HandoffPackage{}, f.err
	}
	pkg := f.pkg
	if !pkg.ID.Valid {
		pkg.ID = pgtype.UUID{Bytes: uuid.New(), Valid: true}
	}
	if pkg.Reason == "" {
		pkg.Reason = in.Reason
	}
	if pkg.Intent == "" {
		pkg.Intent = in.Intent
	}
	if pkg.SuggestedNextStep == "" {
		pkg.SuggestedNextStep = in.SuggestedNextStep
	}
	return pkg, nil
}

type fakeStreamEngine struct {
	calls     int
	lastInput assistant.RunInput
	events    []assistant.AGUIEvent
}

func (f *fakeStreamEngine) RunStream(_ context.Context, input assistant.RunInput) iter.Seq2[assistant.AGUIEvent, error] {
	f.calls++
	f.lastInput = input
	return func(yield func(assistant.AGUIEvent, error) bool) {
		for _, ev := range f.events {
			if !yield(ev, nil) {
				return
			}
		}
	}
}

func TestOrchestrator_StatusHumanHandling(t *testing.T) {
	wsID, convID, visitorID := uuid.New(), uuid.New(), uuid.New()
	convSvc := &fakeConvStore{
		conv: sqlc.Conversation{
			ID:     pgtype.UUID{Bytes: convID, Valid: true},
			Status: string(conversation.StatusHumanHandling),
		},
	}
	engine := &fakeStreamEngine{}
	orch := New(Dependencies{
		ConvSvc: convSvc,
		Engine:  engine,
	})

	var persistedCalls int
	var events []assistant.AGUIEvent
	res, err := orch.Execute(t.Context(), Request{
		WorkspaceID:    wsID,
		ConversationID: convID,
		VisitorID:      visitorID,
		Content:        "在吗，我想补充照片",
		OnVisitorPersisted: func(_ sqlc.Message, runID string) {
			if runID != "" {
				persistedCalls++
			}
		},
	}, func(evt assistant.AGUIEvent, _ int64) {
		events = append(events, evt)
	})
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if convSvc.getCalledCount != 1 || convSvc.appendedCount != 1 {
		t.Fatalf("expected ConvSvc Get=1 Append=1, got Get=%d Append=%d", convSvc.getCalledCount, convSvc.appendedCount)
	}
	if persistedCalls != 1 || !res.VisitorMessagePersisted || !res.RoutedToOperator {
		t.Fatalf("unexpected result/callback: persistedCalls=%d res=%+v", persistedCalls, res)
	}
	if engine.calls != 0 {
		t.Fatalf("expected Engine not to be invoked under human_handling, got %d calls", engine.calls)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %+v", events)
	}
	if ce, ok := events[0].(*aguievents.CustomEvent); !ok || ce.Name != "ROUTED_TO_OPERATOR" || events[1].Type() != aguievents.EventTypeRunFinished {
		t.Fatalf("expected ROUTED_TO_OPERATOR then RUN_FINISHED, got %+v", events)
	}
}

func TestOrchestrator_ExplicitHumanHandoff(t *testing.T) {
	wsID, convID, visitorID := uuid.New(), uuid.New(), uuid.New()
	convSvc := &fakeConvStore{}
	handoffSvc := &fakeHandoffEscalator{}
	engine := &fakeStreamEngine{}
	orch := New(Dependencies{
		ConvSvc:    convSvc,
		HandoffSvc: handoffSvc,
		Engine:     engine,
	})

	var events []assistant.AGUIEvent
	res, err := orch.Execute(t.Context(), Request{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		VisitorID:          visitorID,
		BuyerExternalID:    "buyer-42",
		ConversationStatus: string(conversation.StatusAIHandling),
		Content:            "我要转人工",
		HandoffEntitiesExtras: map[string]any{
			"embed_channel_id": "ch-1",
		},
		HandoffActions: []string{"embed_channel_handoff"},
	}, func(evt assistant.AGUIEvent, _ int64) {
		events = append(events, evt)
	})
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if convSvc.appendedCount != 1 || !res.HandoffCreated {
		t.Fatalf("expected persisted visitor message and HandoffCreated=true, got appended=%d res=%+v", convSvc.appendedCount, res)
	}
	if handoffSvc.calls != 1 {
		t.Fatalf("expected HandoffSvc.Escalate called once, got %d", handoffSvc.calls)
	}
	if handoffSvc.lastInput.VerifiedEntities["embed_channel_id"] != "ch-1" ||
		len(handoffSvc.lastInput.ActionsTaken) != 1 || handoffSvc.lastInput.ActionsTaken[0] != "embed_channel_handoff" {
		t.Fatalf("unexpected Escalate input: %+v", handoffSvc.lastInput)
	}
	if engine.calls != 0 {
		t.Fatalf("expected Engine not to be invoked on explicit human request, got %d calls", engine.calls)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %+v", events)
	}
	if ce, ok := events[0].(*aguievents.CustomEvent); !ok || ce.Name != "HANDOFF_CREATED" || events[1].Type() != aguievents.EventTypeRunFinished {
		t.Fatalf("expected HANDOFF_CREATED then RUN_FINISHED, got %+v", events)
	}
}

func TestOrchestrator_StreamingTurn(t *testing.T) {
	wsID, convID, visitorID := uuid.New(), uuid.New(), uuid.New()
	convSvc := &fakeConvStore{
		conv: sqlc.Conversation{
			Status:             string(conversation.StatusAIHandling),
			ActiveAdkSessionID: "rotated-session-1",
		},
	}
	engine := &fakeStreamEngine{
		events: []assistant.AGUIEvent{
			assistant.NewRunStartedEvent(convID.String(), "run-1"),
			assistant.NewTextMessageContentEvent("msg-1", "您好，"),
			assistant.NewTextMessageContentEvent("msg-1", "已为您查询订单。"),
			assistant.NewRunFinishedEvent(convID.String(), "run-1", nil),
		},
	}
	orch := New(Dependencies{
		ConvSvc: convSvc,
		Engine:  engine,
	})

	var events []assistant.AGUIEvent
	res, err := orch.Execute(t.Context(), Request{
		WorkspaceID:        wsID,
		ConversationID:     convID,
		VisitorID:          visitorID,
		BuyerExternalID:    "buyer-99",
		ConversationStatus: string(conversation.StatusAIHandling),
		Content:            "帮我查下订单",
		PromptText:         "帮我查下订单\n[图片解析]",
		ExtraInstructions:  "<host_context>{\"vip\":true}</host_context>",
	}, func(evt assistant.AGUIEvent, _ int64) {
		events = append(events, evt)
	})
	if err != nil {
		t.Fatalf("Execute returned unexpected error: %v", err)
	}
	if convSvc.appendedCount != 1 || convSvc.lastContent != "帮我查下订单" {
		t.Fatalf("expected persisted raw visitor content, got count=%d content=%q", convSvc.appendedCount, convSvc.lastContent)
	}
	if engine.calls != 1 {
		t.Fatalf("expected Engine called once, got %d", engine.calls)
	}
	if engine.lastInput.UserMessage != "帮我查下订单\n[图片解析]" {
		t.Fatalf("expected PromptText forwarded to Engine, got %q", engine.lastInput.UserMessage)
	}
	if engine.lastInput.ActiveADKSessionID != "rotated-session-1" {
		t.Fatalf("expected ActiveADKSessionID loaded and forwarded to Engine, got %q", engine.lastInput.ActiveADKSessionID)
	}
	if engine.lastInput.Instructions != "<host_context>{\"vip\":true}</host_context>" {
		t.Fatalf("expected ExtraInstructions forwarded to Engine, got %q", engine.lastInput.Instructions)
	}
	if res.Reply != "您好，已为您查询订单。" {
		t.Fatalf("expected assembled Reply, got %q", res.Reply)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 streamed AG-UI events, got %d", len(events))
	}
}

func TestCountAITurnsSinceResetAndMaxTurnsGuard(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	ts := func(min int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: t0.Add(time.Duration(min) * time.Minute), Valid: true}
	}

	// Multiple visitor messages without assistant replies do not count as AI turns.
	msgs := []sqlc.Message{
		{Role: "visitor", CreatedAt: ts(1)},
		{Role: "visitor", CreatedAt: ts(2)},
		{Role: "assistant", CreatedAt: ts(3)},
		{Role: "visitor", CreatedAt: ts(4)},
		{Role: "assistant", CreatedAt: ts(5)},
	}
	if got := countAITurnsSinceReset(msgs, pgtype.Timestamptz{}); got != 2 {
		t.Fatalf("expected 2 AI turns, got %d", got)
	}

	// Operator message resets AI turn counter.
	msgsWithOp := append(msgs,
		sqlc.Message{Role: "operator", CreatedAt: ts(6)},
		sqlc.Message{Role: "assistant", CreatedAt: ts(7)},
	)
	if got := countAITurnsSinceReset(msgsWithOp, pgtype.Timestamptz{}); got != 1 {
		t.Fatalf("expected counter reset after operator reply, got %d", got)
	}

	// context_cleared_at watermark ignores earlier assistant turns.
	if got := countAITurnsSinceReset(msgs, ts(3)); got != 1 {
		t.Fatalf("expected 1 AI turn after context_cleared_at=t+3m, got %d", got)
	}

	// System context_cleared / resolved events also reset counter.
	msgsWithSysReset := append(msgs,
		sqlc.Message{Role: "system", Metadata: []byte(`{"event":"resolved"}`), CreatedAt: ts(6)},
		sqlc.Message{Role: "assistant", CreatedAt: ts(7)},
	)
	if got := countAITurnsSinceReset(msgsWithSysReset, pgtype.Timestamptz{}); got != 1 {
		t.Fatalf("expected counter reset after system resolved event, got %d", got)
	}
}

func TestOrchestrator_EscalateBeforeModelMaxTurnsCheck(t *testing.T) {
	wsID, convID, visitorID := uuid.New(), uuid.New(), uuid.New()
	t0 := time.Now().Add(-10 * time.Minute).UTC()
	convSvc := &fakeConvStore{
		conv: sqlc.Conversation{
			Status:           string(conversation.StatusAIHandling),
			ContextClearedAt: pgtype.Timestamptz{Time: t0, Valid: true},
		},
		msgs: []sqlc.Message{
			{Role: "assistant", CreatedAt: pgtype.Timestamptz{Time: t0.Add(-2 * time.Minute), Valid: true}},
			{Role: "assistant", CreatedAt: pgtype.Timestamptz{Time: t0.Add(1 * time.Minute), Valid: true}},
			{Role: "assistant", CreatedAt: pgtype.Timestamptz{Time: t0.Add(2 * time.Minute), Valid: true}},
		},
	}
	handoffSvc := &fakeHandoffEscalator{}
	engine := &fakeStreamEngine{}
	orch := New(Dependencies{
		ConvSvc:    convSvc,
		HandoffSvc: handoffSvc,
		Engine:     engine,
	})

	activeProfile := &opspro.AgentProfile{
		Slug:                  "vip-concierge",
		MaxTurnsBeforeHandoff: 2,
		SkillSlugs:            []string{"return-refund", "invoice"},
	}
	// Verify countAITurnsSinceReset sees 2 turns post-context_cleared_at >= MaxTurnsBeforeHandoff (2).
	if turns := countAITurnsSinceReset(convSvc.msgs, convSvc.conv.ContextClearedAt); turns != 2 {
		t.Fatalf("expected 2 post-watermark turns, got %d", turns)
	}

	var events []assistant.AGUIEvent
	res, err := orch.escalateBeforeModel(
		t.Context(),
		Request{
			WorkspaceID:     wsID,
			ConversationID:  convID,
			VisitorID:       visitorID,
			BuyerExternalID: "buyer-vip",
			Content:         "为什么还没处理",
		},
		Result{RunID: "run-max"},
		"run-max",
		convID.String(),
		"agent_profile_max_turns_exceeded",
		"next",
		[]string{"agent_profile_max_turns_guardrail"},
		map[string]any{
			"agent_profile_slug":       activeProfile.Slug,
			"max_turns_before_handoff": activeProfile.MaxTurnsBeforeHandoff,
		},
		func(evt assistant.AGUIEvent) {
			events = append(events, evt)
		},
	)
	if err != nil {
		t.Fatalf("escalateBeforeModel error: %v", err)
	}
	if !res.HandoffCreated || res.HandoffReason != "agent_profile_max_turns_exceeded" {
		t.Fatalf("unexpected escalation result: %+v", res)
	}
	if handoffSvc.calls != 1 || engine.calls != 0 || len(events) != 2 {
		t.Fatalf("expected 1 handoff, 0 engine calls, 2 events; got h=%d e=%d ev=%d", handoffSvc.calls, engine.calls, len(events))
	}
}
