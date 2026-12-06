package assistant

import (
	"context"
	"encoding/json"
	"iter"
	"log/slog"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/9Ashwin/vera/internal/runtimefence"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// ConversationStore is the narrow consumer-defined port required by the Assistant runtime
// for reading prior conversation history and persisting assistant replies.
type ConversationStore interface {
	ListMessages(ctx context.Context, workspaceID, convID uuid.UUID) ([]sqlc.Message, error)
	AppendMessage(ctx context.Context, workspaceID, convID uuid.UUID, role, senderType, content string, metadata map[string]any) (sqlc.Message, error)
}

func resolveADKSessionScope(input RunInput, threadID, runID string) (string, string) {
	adkUserID := adkruntime.ScopedUserID(input.WorkspaceID, input.VisitorID, input.BuyerExternalID)
	adkSessionID := strings.TrimSpace(input.ActiveADKSessionID)
	if adkSessionID == "" {
		adkSessionID = strings.TrimSpace(threadID)
	}
	if adkSessionID == "" {
		adkSessionID = runID
	}
	return adkUserID, adkSessionID
}

func buildSyntheticTurnEvents(userText, assistantText string) []*session.Event {
	var events []*session.Event
	now := time.Now().UTC().Truncate(time.Microsecond)
	invID := uuid.NewString()
	if strings.TrimSpace(userText) != "" {
		ev := &session.Event{
			ID:           uuid.NewString(),
			Timestamp:    now,
			InvocationID: invID,
			Author:       "user",
		}
		ev.Content = genai.NewContentFromText(userText, genai.RoleUser)
		events = append(events, ev)
	}
	if strings.TrimSpace(assistantText) != "" {
		ev := &session.Event{
			ID:           uuid.NewString(),
			Timestamp:    now.Add(time.Microsecond),
			InvocationID: invID,
			Author:       adkruntime.SupportAgentName,
		}
		ev.Content = genai.NewContentFromText(assistantText, genai.RoleModel)
		events = append(events, ev)
	}
	return events
}

// persistTurnOutcome atomically persists assistant output and ADK session events inside a runtime-fenced
// transaction when runtimefence.Service is wired, preventing stale/preempted/tombstoned/context-cleared writes.
func (e *Engine) persistTurnOutcome(
	ctx context.Context,
	input RunInput,
	fenceTok runtimefence.Token,
	hasFence bool,
	runID, content string,
	meta map[string]any,
	fencedSess *adkruntime.FencedTurnSessionService,
	adkUserID, adkSessionID string,
	syntheticEvents []*session.Event,
) bool {
	turnEvents := syntheticEvents
	if fencedSess != nil {
		turnEvents = fencedSess.PendingEvents()
	}

	if hasFence && e.fenceSvc != nil {
		err := e.fenceSvc.GuardTx(ctx, fenceTok, func(q *sqlc.Queries) error {
			if q == nil {
				if e.convSvc != nil {
					_, err := e.convSvc.AppendMessage(ctx, input.WorkspaceID, input.ConversationID, "assistant", "assistant", content, meta)
					return err
				}
				return nil
			}
			rawMeta := []byte(`{}`)
			if meta != nil {
				if b, err := json.Marshal(meta); err == nil {
					rawMeta = b
				}
			}
			if _, err := q.CreateMessage(ctx, sqlc.CreateMessageParams{
				ConversationID: pgtype.UUID{Bytes: input.ConversationID, Valid: true},
				WorkspaceID:    pgtype.UUID{Bytes: input.WorkspaceID, Valid: true},
				Role:           "assistant",
				SenderID:       "assistant",
				Content:        content,
				Metadata:       rawMeta,
			}); err != nil {
				return err
			}
			if pgSess, ok := e.adkSessionSvc.(*adkruntime.PGSessionService); ok && len(turnEvents) > 0 {
				return pgSess.PersistTurnEventsTx(
					ctx, q,
					adkruntime.DefaultAppName, adkUserID, adkSessionID,
					pgtype.UUID{Bytes: input.ConversationID, Valid: true},
					turnEvents,
				)
			}
			return nil
		})
		if err != nil {
			slog.InfoContext(ctx, "runtime fence aborted stale assistant persistence",
				"conversation_id", input.ConversationID.String(),
				"run_id", runID,
				"reason", err)
			return false
		}
		if _, isPG := e.adkSessionSvc.(*adkruntime.PGSessionService); !isPG {
			flushSessionEvents(ctx, fencedSess, e.adkSessionSvc, input.ConversationID, adkUserID, adkSessionID, turnEvents)
		}
		return true
	}

	if e.convSvc != nil {
		if _, err := e.convSvc.AppendMessage(ctx, input.WorkspaceID, input.ConversationID, "assistant", "assistant", content, meta); err != nil {
			return false
		}
	}
	flushSessionEvents(ctx, fencedSess, e.adkSessionSvc, input.ConversationID, adkUserID, adkSessionID, turnEvents)
	return true
}

func flushSessionEvents(
	ctx context.Context,
	fencedSess *adkruntime.FencedTurnSessionService,
	sessSvc session.Service,
	convID uuid.UUID,
	adkUserID, adkSessionID string,
	events []*session.Event,
) {
	if fencedSess != nil {
		_ = fencedSess.FlushToInner(ctx)
		return
	}
	if sessSvc == nil || len(events) == 0 {
		return
	}
	sessCtx := adkruntime.WithSessionConversationID(ctx, convID)
	getResp, err := sessSvc.Get(sessCtx, &session.GetRequest{
		AppName:   adkruntime.DefaultAppName,
		UserID:    adkUserID,
		SessionID: adkSessionID,
	})
	var target session.Session
	if err != nil {
		cResp, cErr := sessSvc.Create(sessCtx, &session.CreateRequest{
			AppName:   adkruntime.DefaultAppName,
			UserID:    adkUserID,
			SessionID: adkSessionID,
		})
		if cErr != nil {
			return
		}
		target = cResp.Session
	} else {
		target = getResp.Session
	}
	for _, ev := range events {
		_ = sessSvc.AppendEvent(ctx, target, ev)
	}
}

func (e *Engine) indexTurnMemory(
	ctx context.Context,
	adkUserID, adkSessionID string,
	fencedSess *adkruntime.FencedTurnSessionService,
) {
	if e.adkMemorySvc == nil || fencedSess == nil {
		return
	}
	memEvents := fencedSess.IndexableMemoryEvents(redact.Redact)
	if len(memEvents) == 0 {
		return
	}
	memSess := &memorySessionStub{
		appName:   adkruntime.DefaultAppName,
		userID:    adkUserID,
		sessionID: adkSessionID,
		events:    memEvents,
	}
	if err := e.adkMemorySvc.AddSessionToMemory(ctx, memSess); err != nil {
		slog.WarnContext(ctx, "add turn to ADK memory failed",
			"user_id", adkUserID, "session_id", adkSessionID, "error", err)
	}
}

type memorySessionStub struct {
	appName   string
	userID    string
	sessionID string
	events    []*session.Event
}

func (m *memorySessionStub) ID() string                { return m.sessionID }
func (m *memorySessionStub) AppName() string           { return m.appName }
func (m *memorySessionStub) UserID() string            { return m.userID }
func (m *memorySessionStub) State() session.State      { return emptyMemoryState{} }
func (m *memorySessionStub) Events() session.Events    { return memoryEventsSlice(m.events) }
func (m *memorySessionStub) LastUpdateTime() time.Time { return time.Now().UTC() }

type emptyMemoryState struct{}

func (emptyMemoryState) Get(string) (any, error) { return nil, session.ErrStateKeyNotExist }
func (emptyMemoryState) Set(string, any) error   { return nil }
func (emptyMemoryState) All() iter.Seq2[string, any] {
	return func(func(string, any) bool) {}
}

type memoryEventsSlice []*session.Event

func (m memoryEventsSlice) Len() int { return len(m) }
func (m memoryEventsSlice) At(i int) *session.Event {
	if i < 0 || i >= len(m) {
		return nil
	}
	return m[i]
}
func (m memoryEventsSlice) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		for _, ev := range m {
			if !yield(ev) {
				return
			}
		}
	}
}
