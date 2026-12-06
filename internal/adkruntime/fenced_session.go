package adkruntime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/platform"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// ScopedUserID namespaces ADK sessions and memories by workspace so distinct tenants
// sharing demo buyer external IDs never share state or recalled conversation history.
func ScopedUserID(workspaceID, visitorID uuid.UUID, buyerExternalID string) string {
	actor := cmp.Or(strings.TrimSpace(buyerExternalID), "")
	if actor == "" && visitorID != uuid.Nil {
		actor = visitorID.String()
	}
	if actor == "" {
		actor = "visitor"
	}
	if workspaceID == uuid.Nil {
		return actor
	}
	return workspaceID.String() + ":" + actor
}

// PersistTurnEventsTx commits non-partial ADK events and their app/user/session state deltas
// inside a caller-owned PostgreSQL transaction (typically guarded by runtimefence.GuardTx).
func (s *PGSessionService) PersistTurnEventsTx(
	ctx context.Context,
	txq *sqlc.Queries,
	appName, userID, sessionID string,
	conversationID pgtype.UUID,
	events []*session.Event,
) error {
	if s == nil || txq == nil || len(events) == 0 {
		return nil
	}
	appName = cmp.Or(strings.TrimSpace(appName), DefaultAppName)
	userID = cmp.Or(strings.TrimSpace(userID), "visitor")
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("adkruntime: sessionID is required to persist turn events")
	}

	var persistable []*session.Event
	appDelta := make(map[string]any)
	userDelta := make(map[string]any)
	sessionDelta := make(map[string]any)
	lastTS := platform.Now(ctx).UTC().Truncate(time.Microsecond)

	for _, ev := range events {
		if ev == nil || ev.Partial {
			continue
		}
		if err := validateRequestedAuthConfigs(ev.Actions.RequestedAuthConfigs); err != nil {
			return fmt.Errorf("adkruntime: persist event %q: %w", ev.ID, err)
		}
		cloned := cloneEventForStorage(ctx, ev)
		aD, uD, sD := extractStateDeltas(cloned.Actions.StateDelta)
		maps.Copy(appDelta, aD)
		maps.Copy(userDelta, uD)
		maps.Copy(sessionDelta, sD)
		if !cloned.Timestamp.IsZero() {
			lastTS = cloned.Timestamp
		}
		persistable = append(persistable, cloned)
	}
	if len(persistable) == 0 {
		return nil
	}

	lastTSPG := pgtype.Timestamptz{Time: lastTS, Valid: true}

	// Deterministic lock order: app state -> user state -> adk_sessions row lock.
	if len(appDelta) > 0 {
		if _, err := loadAndMaybeUpdateAppState(ctx, txq, appName, appDelta, lastTSPG); err != nil {
			return err
		}
	}
	if len(userDelta) > 0 {
		if _, err := loadAndMaybeUpdateUserState(ctx, txq, appName, userID, userDelta, lastTSPG); err != nil {
			return err
		}
	}

	if err := txq.EnsureADKSession(ctx, sqlc.EnsureADKSessionParams{
		AppName:        appName,
		UserID:         userID,
		SessionID:      sessionID,
		ConversationID: conversationID,
		State:          json.RawMessage(`{}`),
		CreatedAt:      lastTSPG,
		UpdatedAt:      lastTSPG,
	}); err != nil {
		return fmt.Errorf("adkruntime: ensure adk session: %w", err)
	}

	sessRow, err := txq.GetADKSessionForUpdate(ctx, sqlc.GetADKSessionForUpdateParams{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
	})
	if err != nil {
		return fmt.Errorf("adkruntime: lock adk session: %w", err)
	}

	sessState, err := unmarshalStateMap(sessRow.State)
	if err != nil {
		return fmt.Errorf("adkruntime: decode session state: %w", err)
	}
	if len(sessionDelta) > 0 {
		maps.Copy(sessState, sessionDelta)
	}
	sessStateJSON, err := marshalStateMap(sessState)
	if err != nil {
		return fmt.Errorf("adkruntime: marshal session state: %w", err)
	}

	for _, ev := range persistable {
		payloadJSON, mErr := json.Marshal(ev)
		if mErr != nil {
			return fmt.Errorf("adkruntime: marshal event %q: %w", ev.ID, mErr)
		}
		tsPG := pgtype.Timestamptz{Time: ev.Timestamp, Valid: true}
		if _, iErr := txq.InsertADKEvent(ctx, sqlc.InsertADKEventParams{
			AppName:        appName,
			UserID:         userID,
			SessionID:      sessionID,
			EventID:        ev.ID,
			Author:         ev.Author,
			InvocationID:   ev.InvocationID,
			Branch:         ev.Branch,
			EventTimestamp: tsPG,
			Payload:        payloadJSON,
		}); iErr != nil {
			return fmt.Errorf("adkruntime: insert adk event: %w", iErr)
		}
	}

	if _, err := txq.UpdateADKSessionState(ctx, sqlc.UpdateADKSessionStateParams{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
		State:     sessStateJSON,
		UpdatedAt: lastTSPG,
	}); err != nil {
		return fmt.Errorf("adkruntime: update session state: %w", err)
	}
	return nil
}

// AppendEventsEnsureSession loads the target session (creating it idempotently if ErrNotFound)
// and appends all events in order.
func AppendEventsEnsureSession(
	ctx context.Context,
	svc session.Service,
	appName, userID, sessionID string,
	convID uuid.UUID,
	events []*session.Event,
) error {
	if svc == nil || len(events) == 0 {
		return nil
	}
	appName = cmp.Or(strings.TrimSpace(appName), DefaultAppName)
	userID = cmp.Or(strings.TrimSpace(userID), "visitor")
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("adkruntime: sessionID is required")
	}
	sessCtx := WithSessionConversationID(ctx, convID)
	getResp, err := svc.Get(sessCtx, &session.GetRequest{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
	})
	var targetSess session.Session
	if err != nil {
		if !errors.Is(err, session.ErrNotFound) {
			return err
		}
		createResp, cErr := svc.Create(sessCtx, &session.CreateRequest{
			AppName:   appName,
			UserID:    userID,
			SessionID: sessionID,
		})
		if cErr != nil {
			return cErr
		}
		targetSess = createResp.Session
	} else {
		targetSess = getResp.Session
	}
	for _, ev := range events {
		if ev == nil {
			continue
		}
		if aErr := svc.AppendEvent(ctx, targetSess, cloneEventForStorage(ctx, ev)); aErr != nil {
			return aErr
		}
	}
	return nil
}

// AppendOperatorReply records a human operator's public reply directly into the active ADK session
// using SupportAgentName + RoleModel so future AI turns continue seamlessly without foreign-author rewrites.
func (s *PGSessionService) AppendOperatorReply(
	ctx context.Context,
	userID, sessionID string,
	conversationID uuid.UUID,
	operatorName, content string,
) error {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil
	}
	userID = cmp.Or(strings.TrimSpace(userID), "visitor")
	sessionID = cmp.Or(strings.TrimSpace(sessionID), conversationID.String())
	if sessionID == "" {
		return errors.New("adkruntime: sessionID is required for operator reply")
	}

	ev := &session.Event{
		ID:        platform.NewUUID(ctx),
		Timestamp: platform.Now(ctx).UTC().Truncate(time.Microsecond),
		Author:    SupportAgentName,
	}
	ev.CustomMetadata = map[string]any{
		"source":        "human_operator",
		"operator_name": strings.TrimSpace(operatorName),
	}
	ev.LLMResponse.Content = genai.NewContentFromText("[人工坐席回复] "+trimmed, genai.RoleModel)
	return AppendEventsEnsureSession(ctx, s, DefaultAppName, userID, sessionID, conversationID, []*session.Event{ev})
}

// FencedTurnSessionService wraps a backing session.Service for a single AI turn, buffering all
// Create/AppendEvent writes in memory so preempted, tombstoned, or aborted turns never mutate storage
// before commit, while preserving full live ADK Session identity for mid-turn compaction and tools.
type FencedTurnSessionService struct {
	inner     session.Service
	appName   string
	userID    string
	sessionID string
	convID    uuid.UUID

	mu            sync.RWMutex
	loaded        bool
	exists        bool
	state         map[string]any
	allEvents     []*session.Event
	pendingEvents []*session.Event
	updatedAt     time.Time
	sess          *fencedSession
}

var _ session.Service = (*FencedTurnSessionService)(nil)

// NewFencedTurnSessionService creates a staged per-turn session.Service backed by inner.
func NewFencedTurnSessionService(
	inner session.Service,
	appName, userID, sessionID string,
	conversationID uuid.UUID,
) *FencedTurnSessionService {
	if inner == nil {
		inner = session.InMemoryService()
	}
	return &FencedTurnSessionService{
		inner:     inner,
		appName:   cmp.Or(strings.TrimSpace(appName), DefaultAppName),
		userID:    cmp.Or(strings.TrimSpace(userID), "visitor"),
		sessionID: cmp.Or(strings.TrimSpace(sessionID), uuid.NewString()),
		convID:    conversationID,
		state:     make(map[string]any),
	}
}

func (s *FencedTurnSessionService) targetMatches(appName, userID, sessionID string) bool {
	return cmp.Or(strings.TrimSpace(appName), DefaultAppName) == s.appName &&
		cmp.Or(strings.TrimSpace(userID), "visitor") == s.userID &&
		(sessionID == "" || sessionID == s.sessionID)
}

func (s *FencedTurnSessionService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: create session request is nil")
	}
	if !s.targetMatches(req.AppName, req.UserID, req.SessionID) {
		return s.inner.Create(ctx, req)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exists {
		return nil, fmt.Errorf("session %q already exists", s.sessionID)
	}
	s.loaded = true
	s.exists = true
	s.state = make(map[string]any, len(req.State))
	for k, v := range req.State {
		s.state[k] = v
	}
	s.allEvents = nil
	s.pendingEvents = nil
	s.updatedAt = platform.Now(ctx).UTC().Truncate(time.Microsecond)
	s.sess = &fencedSession{svc: s}
	return &session.CreateResponse{Session: s.sess}, nil
}

func (s *FencedTurnSessionService) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: get session request is nil")
	}
	if !s.targetMatches(req.AppName, req.UserID, req.SessionID) {
		return s.inner.Get(ctx, req)
	}

	s.mu.Lock()
	if !s.loaded {
		resp, err := s.inner.Get(ctx, &session.GetRequest{
			AppName:   s.appName,
			UserID:    s.userID,
			SessionID: s.sessionID,
		})
		if err != nil {
			if errors.Is(err, session.ErrNotFound) {
				s.loaded = true
				s.exists = false
				s.mu.Unlock()
				return nil, fmt.Errorf("%w: %q", session.ErrNotFound, req.SessionID)
			}
			s.mu.Unlock()
			return nil, err
		}
		if resp != nil && resp.Session != nil {
			s.loaded = true
			s.exists = true
			s.state = make(map[string]any)
			for k, v := range resp.Session.State().All() {
				s.state[k] = v
			}
			for ev := range resp.Session.Events().All() {
				s.allEvents = append(s.allEvents, ev)
			}
			s.updatedAt = resp.Session.LastUpdateTime()
			s.sess = &fencedSession{svc: s}
		}
	}
	if !s.exists {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %q", session.ErrNotFound, req.SessionID)
	}
	if !req.ExcludeEvents && req.After.IsZero() && req.NumRecentEvents <= 0 {
		sess := s.sess
		s.mu.Unlock()
		return &session.GetResponse{Session: sess}, nil
	}

	var filteredEvents []*session.Event
	if !req.ExcludeEvents {
		for _, ev := range s.allEvents {
			if ev == nil {
				continue
			}
			if !req.After.IsZero() && ev.Timestamp.Before(req.After) {
				continue
			}
			filteredEvents = append(filteredEvents, ev)
		}
		if req.NumRecentEvents > 0 && len(filteredEvents) > req.NumRecentEvents {
			filteredEvents = filteredEvents[len(filteredEvents)-req.NumRecentEvents:]
		}
	}
	snap := newPGSession(s.appName, s.userID, s.sessionID, s.state, filteredEvents, s.updatedAt)
	s.mu.Unlock()
	return &session.GetResponse{Session: snap}, nil
}

func (s *FencedTurnSessionService) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	return s.inner.List(ctx, req)
}

func (s *FencedTurnSessionService) Delete(ctx context.Context, req *session.DeleteRequest) error {
	return s.inner.Delete(ctx, req)
}

func (s *FencedTurnSessionService) AppendEvent(ctx context.Context, curSession session.Session, event *session.Event) error {
	if curSession == nil {
		return errors.New("adkruntime: session is nil")
	}
	if event == nil {
		return errors.New("adkruntime: event is nil")
	}
	if !s.targetMatches(curSession.AppName(), curSession.UserID(), curSession.ID()) {
		return s.inner.AppendEvent(ctx, curSession, event)
	}
	if event.Partial {
		return nil
	}
	if err := validateRequestedAuthConfigs(event.Actions.RequestedAuthConfigs); err != nil {
		return fmt.Errorf("cannot append event: %w", err)
	}
	if event.ID == "" {
		event.ID = platform.NewUUID(ctx)
	}
	ts := event.Timestamp
	if ts.IsZero() {
		ts = platform.Now(ctx)
	}
	ts = ts.UTC().Truncate(time.Microsecond)
	event.Timestamp = ts

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.exists {
		return fmt.Errorf("%w: %q", session.ErrNotFound, curSession.ID())
	}
	for k, v := range event.Actions.StateDelta {
		s.state[k] = v
	}

	evCopy := cloneEventForStorage(ctx, event)
	stripTempDeltaInPlace(event)

	s.allEvents = append(s.allEvents, evCopy)
	s.pendingEvents = append(s.pendingEvents, evCopy)
	s.updatedAt = ts
	return nil
}

// ReplaceFinalAssistantText updates the final model text event in PendingEvents (or appends one if
// outbound guardrails / early-exit handlers produced a new final reply) before atomic persistence.
func (s *FencedTurnSessionService) ReplaceFinalAssistantText(finalText string) {
	trimmed := strings.TrimSpace(finalText)
	if s == nil || trimmed == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.pendingEvents) - 1; i >= 0; i-- {
		ev := s.pendingEvents[i]
		if ev == nil || ev.Content == nil || ev.Content.Role != genai.RoleModel || eventHasFunctionCall(ev) {
			continue
		}
		cp := *ev
		cp.Content = genai.NewContentFromText(trimmed, genai.RoleModel)
		s.pendingEvents[i] = &cp
		for j := len(s.allEvents) - 1; j >= 0; j-- {
			if s.allEvents[j] == ev {
				s.allEvents[j] = &cp
				break
			}
		}
		return
	}

	invID := ""
	for _, ev := range s.pendingEvents {
		if ev != nil && ev.InvocationID != "" {
			invID = ev.InvocationID
			break
		}
	}
	ts := time.Now().UTC().Truncate(time.Microsecond)
	ev := &session.Event{
		ID:           uuid.NewString(),
		Timestamp:    ts,
		InvocationID: invID,
		Author:       SupportAgentName,
	}
	ev.LLMResponse.Content = genai.NewContentFromText(trimmed, genai.RoleModel)
	s.pendingEvents = append(s.pendingEvents, ev)
	s.allEvents = append(s.allEvents, ev)
	s.updatedAt = ts
}

// PendingEvents returns a shallow slice clone of events buffered during this turn.
func (s *FencedTurnSessionService) PendingEvents() []*session.Event {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.pendingEvents)
}

// FlushToInner commits buffered turn events to non-PG session.Service implementations (e.g. InMemoryService).
func (s *FencedTurnSessionService) FlushToInner(ctx context.Context) error {
	if s == nil || s.inner == nil {
		return nil
	}
	return AppendEventsEnsureSession(ctx, s.inner, s.appName, s.userID, s.sessionID, s.convID, s.PendingEvents())
}

// IndexableMemoryEvents extracts clean, redacted user + final assistant text events for long-term memory.
func (s *FencedTurnSessionService) IndexableMemoryEvents(redactFn func(string) string) []*session.Event {
	events := s.PendingEvents()
	if len(events) == 0 {
		return nil
	}
	var userEv, modelEv *session.Event
	for _, ev := range events {
		if ev == nil || ev.Content == nil {
			continue
		}
		txt := extractPlainNonThoughtText(ev.Content)
		if txt == "" {
			continue
		}
		if redactFn != nil {
			txt = redactFn(txt)
		}
		if ev.Author == "user" && userEv == nil {
			cp := *ev
			cp.Content = genai.NewContentFromText(txt, genai.RoleUser)
			userEv = &cp
		} else if ev.Content.Role == genai.RoleModel && !eventHasFunctionCall(ev) {
			cp := *ev
			cp.Content = genai.NewContentFromText(txt, genai.RoleModel)
			modelEv = &cp
		}
	}
	var out []*session.Event
	if userEv != nil {
		out = append(out, userEv)
	}
	if modelEv != nil {
		out = append(out, modelEv)
	}
	return out
}

func extractPlainNonThoughtText(c *genai.Content) string {
	if c == nil {
		return ""
	}
	var sb strings.Builder
	for _, p := range c.Parts {
		if p != nil && !p.Thought && p.Text != "" {
			if sb.Len() > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(sb.String())
}

func eventHasFunctionCall(ev *session.Event) bool {
	if ev == nil || ev.Content == nil {
		return false
	}
	for _, p := range ev.Content.Parts {
		if p != nil && p.FunctionCall != nil {
			return true
		}
	}
	return false
}

func cloneEventForStorage(ctx context.Context, ev *session.Event) *session.Event {
	cp := *ev
	if cp.ID == "" {
		cp.ID = platform.NewUUID(ctx)
	}
	if cp.Timestamp.IsZero() {
		cp.Timestamp = platform.Now(ctx)
	}
	cp.Timestamp = cp.Timestamp.UTC().Truncate(time.Microsecond)
	if len(ev.Actions.StateDelta) > 0 {
		cp.Actions.StateDelta = maps.Clone(ev.Actions.StateDelta)
		stripTempDeltaInPlace(&cp)
	}
	if len(ev.CustomMetadata) > 0 {
		cp.CustomMetadata = maps.Clone(ev.CustomMetadata)
	}
	return &cp
}

type fencedSession struct {
	svc *FencedTurnSessionService
}

func (s *fencedSession) ID() string             { return s.svc.sessionID }
func (s *fencedSession) AppName() string        { return s.svc.appName }
func (s *fencedSession) UserID() string         { return s.svc.userID }
func (s *fencedSession) State() session.State   { return &fencedState{svc: s.svc} }
func (s *fencedSession) Events() session.Events { return &fencedEvents{svc: s.svc} }
func (s *fencedSession) LastUpdateTime() time.Time {
	s.svc.mu.RLock()
	defer s.svc.mu.RUnlock()
	return s.svc.updatedAt
}

type fencedState struct{ svc *FencedTurnSessionService }

func (st *fencedState) Get(key string) (any, error) {
	st.svc.mu.RLock()
	defer st.svc.mu.RUnlock()
	val, ok := st.svc.state[key]
	if !ok {
		return nil, session.ErrStateKeyNotExist
	}
	return val, nil
}

func (st *fencedState) Set(key string, val any) error {
	st.svc.mu.Lock()
	defer st.svc.mu.Unlock()
	st.svc.state[key] = val
	return nil
}

func (st *fencedState) All() iter.Seq2[string, any] {
	st.svc.mu.RLock()
	snap := maps.Clone(st.svc.state)
	st.svc.mu.RUnlock()
	return func(yield func(string, any) bool) {
		for k, v := range snap {
			if !yield(k, v) {
				return
			}
		}
	}
}

type fencedEvents struct{ svc *FencedTurnSessionService }

func (e *fencedEvents) All() iter.Seq[*session.Event] {
	e.svc.mu.RLock()
	snap := slices.Clone(e.svc.allEvents)
	e.svc.mu.RUnlock()
	return func(yield func(*session.Event) bool) {
		for _, ev := range snap {
			if !yield(ev) {
				return
			}
		}
	}
}

func (e *fencedEvents) Len() int {
	e.svc.mu.RLock()
	defer e.svc.mu.RUnlock()
	return len(e.svc.allEvents)
}

func (e *fencedEvents) At(i int) *session.Event {
	e.svc.mu.RLock()
	defer e.svc.mu.RUnlock()
	if i < 0 || i >= len(e.svc.allEvents) {
		return nil
	}
	return e.svc.allEvents[i]
}
