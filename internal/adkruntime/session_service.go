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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/adk/v2/platform"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool/toolauth"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

type conversationIDCtxKey struct{}

// WithSessionConversationID binds an optional Vera conversation UUID to ctx so
// PGSessionService.Create links adk_sessions.conversation_id when creating a session.
func WithSessionConversationID(ctx context.Context, conversationID uuid.UUID) context.Context {
	if conversationID == uuid.Nil {
		return ctx
	}
	return context.WithValue(ctx, conversationIDCtxKey{}, conversationID)
}

func sessionConversationIDFromContext(ctx context.Context) pgtype.UUID {
	if ctx == nil {
		return pgtype.UUID{}
	}
	id, ok := ctx.Value(conversationIDCtxKey{}).(uuid.UUID)
	if !ok || id == uuid.Nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: id, Valid: true}
}

// PGSessionService is a native pgx/sqlc PostgreSQL implementation of ADK's session.Service.
type PGSessionService struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

var _ session.Service = (*PGSessionService)(nil)

// NewPGSessionService creates a PostgreSQL-backed ADK session.Service.
func NewPGSessionService(pool *pgxpool.Pool) *PGSessionService {
	return &PGSessionService{
		pool:    pool,
		queries: sqlc.New(pool),
	}
}

// Create creates a new session, splits app:/user:/session state scopes, and persists them atomically.
func (s *PGSessionService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: create session request is nil")
	}
	if req.AppName == "" || req.UserID == "" {
		return nil, fmt.Errorf("app_name and user_id are required, got app_name: %q, user_id: %q", req.AppName, req.UserID)
	}

	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = platform.NewUUID(ctx)
	}

	now := platform.Now(ctx).UTC().Truncate(time.Microsecond)
	nowPG := pgtype.Timestamptz{Time: now, Valid: true}
	appDelta, userDelta, sessionState := extractStateDeltas(req.State)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("adkruntime: begin create session tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := s.queries.WithTx(tx)

	// Deterministic lock order: app state -> user state -> session.
	appState, err := loadAndMaybeUpdateAppState(ctx, txq, req.AppName, appDelta, nowPG)
	if err != nil {
		return nil, err
	}
	userState, err := loadAndMaybeUpdateUserState(ctx, txq, req.AppName, req.UserID, userDelta, nowPG)
	if err != nil {
		return nil, err
	}

	sessionStateJSON, err := marshalStateMap(sessionState)
	if err != nil {
		return nil, fmt.Errorf("adkruntime: marshal session state: %w", err)
	}

	createdRow, err := txq.CreateADKSession(ctx, sqlc.CreateADKSessionParams{
		AppName:        req.AppName,
		UserID:         req.UserID,
		SessionID:      sessionID,
		ConversationID: sessionConversationIDFromContext(ctx),
		State:          sessionStateJSON,
		CreatedAt:      nowPG,
		UpdatedAt:      nowPG,
	})
	if err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			return nil, fmt.Errorf("session %q already exists: %w", sessionID, err)
		}
		return nil, fmt.Errorf("adkruntime: create session: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("adkruntime: commit create session: %w", err)
	}

	merged := mergeStates(appState, userState, sessionState)
	return &session.CreateResponse{
		Session: newPGSession(
			createdRow.AppName,
			createdRow.UserID,
			createdRow.SessionID,
			merged,
			nil,
			createdRow.UpdatedAt.Time.UTC().Truncate(time.Microsecond),
		),
	}, nil
}

// Get retrieves a session with merged app/user/session state and filtered events.
func (s *PGSessionService) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: get session request is nil")
	}
	if req.AppName == "" || req.UserID == "" || req.SessionID == "" {
		return nil, fmt.Errorf("app_name, user_id, session_id are required, got app_name: %q, user_id: %q, session_id: %q", req.AppName, req.UserID, req.SessionID)
	}

	row, err := s.queries.GetADKSession(ctx, sqlc.GetADKSessionParams{
		AppName:   req.AppName,
		UserID:    req.UserID,
		SessionID: req.SessionID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: %q", session.ErrNotFound, req.SessionID)
		}
		return nil, fmt.Errorf("adkruntime: get session: %w", err)
	}

	sessionState, err := unmarshalStateMap(row.State)
	if err != nil {
		return nil, fmt.Errorf("adkruntime: decode session state: %w", err)
	}

	appState, err := fetchAppState(ctx, s.queries, req.AppName)
	if err != nil {
		return nil, err
	}
	userState, err := fetchUserState(ctx, s.queries, req.AppName, req.UserID)
	if err != nil {
		return nil, err
	}

	var events []*session.Event
	if !req.ExcludeEvents {
		var afterTS pgtype.Timestamptz
		if !req.After.IsZero() {
			afterTS = pgtype.Timestamptz{Time: req.After.UTC().Truncate(time.Microsecond), Valid: true}
		}

		var eventRows []sqlc.AdkEvent
		if req.NumRecentEvents > 0 {
			eventRows, err = s.queries.ListRecentADKEvents(ctx, sqlc.ListRecentADKEventsParams{
				AppName:        req.AppName,
				UserID:         req.UserID,
				SessionID:      req.SessionID,
				Limit:          int32(req.NumRecentEvents),
				AfterTimestamp: afterTS,
			})
			if err != nil {
				return nil, fmt.Errorf("adkruntime: list recent events: %w", err)
			}
			slices.Reverse(eventRows)
		} else {
			eventRows, err = s.queries.ListADKEvents(ctx, sqlc.ListADKEventsParams{
				AppName:        req.AppName,
				UserID:         req.UserID,
				SessionID:      req.SessionID,
				AfterTimestamp: afterTS,
			})
			if err != nil {
				return nil, fmt.Errorf("adkruntime: list events: %w", err)
			}
		}

		events = make([]*session.Event, 0, len(eventRows))
		for _, er := range eventRows {
			ev, decErr := decodeADKEvent(er)
			if decErr != nil {
				return nil, decErr
			}
			events = append(events, ev)
		}
	}

	return &session.GetResponse{
		Session: newPGSession(
			row.AppName,
			row.UserID,
			row.SessionID,
			mergeStates(appState, userState, sessionState),
			events,
			row.UpdatedAt.Time.UTC().Truncate(time.Microsecond),
		),
	}, nil
}

// List returns sessions for an app (and optional user) ordered by updated_at ASC, user_id ASC, session_id ASC.
func (s *PGSessionService) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	if req == nil {
		return nil, errors.New("adkruntime: list sessions request is nil")
	}
	if req.AppName == "" {
		return nil, fmt.Errorf("app_name is required, got app_name: %q", req.AppName)
	}

	rows, err := s.queries.ListADKSessions(ctx, sqlc.ListADKSessionsParams{
		AppName: req.AppName,
		UserID:  req.UserID,
	})
	if err != nil {
		return nil, fmt.Errorf("adkruntime: list sessions: %w", err)
	}
	if len(rows) == 0 {
		return &session.ListResponse{Sessions: []session.Session{}}, nil
	}

	appState, err := fetchAppState(ctx, s.queries, req.AppName)
	if err != nil {
		return nil, err
	}

	userStates := make(map[string]map[string]any)
	if req.UserID != "" {
		us, uErr := fetchUserState(ctx, s.queries, req.AppName, req.UserID)
		if uErr != nil {
			return nil, uErr
		}
		userStates[req.UserID] = us
	} else {
		usRows, uErr := s.queries.ListADKUserStatesByApp(ctx, req.AppName)
		if uErr != nil {
			return nil, fmt.Errorf("adkruntime: list user states: %w", uErr)
		}
		for _, ur := range usRows {
			decoded, dErr := unmarshalStateMap(ur.State)
			if dErr != nil {
				return nil, fmt.Errorf("adkruntime: decode user state: %w", dErr)
			}
			userStates[ur.UserID] = decoded
		}
	}

	sessions := make([]session.Session, 0, len(rows))
	for _, row := range rows {
		sessState, dErr := unmarshalStateMap(row.State)
		if dErr != nil {
			return nil, fmt.Errorf("adkruntime: decode session state: %w", dErr)
		}
		sessions = append(sessions, newPGSession(
			row.AppName,
			row.UserID,
			row.SessionID,
			mergeStates(appState, userStates[row.UserID], sessState),
			nil,
			row.UpdatedAt.Time.UTC().Truncate(time.Microsecond),
		))
	}
	return &session.ListResponse{Sessions: sessions}, nil
}

// Delete removes a session (and its cascaded events) idempotently.
func (s *PGSessionService) Delete(ctx context.Context, req *session.DeleteRequest) error {
	if req == nil {
		return errors.New("adkruntime: delete session request is nil")
	}
	if req.AppName == "" || req.UserID == "" || req.SessionID == "" {
		return fmt.Errorf("app_name, user_id, session_id are required, got app_name: %q, user_id: %q, session_id: %q", req.AppName, req.UserID, req.SessionID)
	}
	_, err := s.queries.DeleteADKSession(ctx, sqlc.DeleteADKSessionParams{
		AppName:   req.AppName,
		UserID:    req.UserID,
		SessionID: req.SessionID,
	})
	if err != nil {
		return fmt.Errorf("adkruntime: delete session: %w", err)
	}
	return nil
}

// AppendEvent persists a non-partial event and applies its state delta atomically in PostgreSQL.
func (s *PGSessionService) AppendEvent(ctx context.Context, curSession session.Session, event *session.Event) error {
	if curSession == nil {
		return errors.New("adkruntime: session is nil")
	}
	if event == nil {
		return errors.New("adkruntime: event is nil")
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
	if !event.Timestamp.IsZero() {
		event.Timestamp = event.Timestamp.UTC().Truncate(time.Microsecond)
	}

	// Keep temp: keys in memory on the caller's live session, but strip them before persistence.
	pgSess, isLocal := curSession.(*pgSession)
	if isLocal && len(event.Actions.StateDelta) > 0 {
		pgSess.mu.Lock()
		for k, v := range event.Actions.StateDelta {
			if strings.HasPrefix(k, session.KeyPrefixTemp) {
				pgSess.state[k] = v
			}
		}
		pgSess.mu.Unlock()
	}

	stripTempDeltaInPlace(event)

	storedTS := event.Timestamp
	if storedTS.IsZero() {
		storedTS = platform.Now(ctx).UTC().Truncate(time.Microsecond)
	}
	storedTSPG := pgtype.Timestamptz{Time: storedTS, Valid: true}

	payloadJSON, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("adkruntime: marshal event payload: %w", err)
	}

	appDelta, userDelta, sessionDelta := extractStateDeltas(event.Actions.StateDelta)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("adkruntime: begin append event tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := s.queries.WithTx(tx)

	// Deterministic lock order: app state -> user state -> session.
	if len(appDelta) > 0 {
		if _, err := loadAndMaybeUpdateAppState(ctx, txq, curSession.AppName(), appDelta, storedTSPG); err != nil {
			return err
		}
	}
	if len(userDelta) > 0 {
		if _, err := loadAndMaybeUpdateUserState(ctx, txq, curSession.AppName(), curSession.UserID(), userDelta, storedTSPG); err != nil {
			return err
		}
	}

	sessRow, err := txq.GetADKSessionForUpdate(ctx, sqlc.GetADKSessionForUpdateParams{
		AppName:   curSession.AppName(),
		UserID:    curSession.UserID(),
		SessionID: curSession.ID(),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: %q", session.ErrNotFound, curSession.ID())
		}
		return fmt.Errorf("adkruntime: lock session: %w", err)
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

	if _, err := txq.InsertADKEvent(ctx, sqlc.InsertADKEventParams{
		AppName:        curSession.AppName(),
		UserID:         curSession.UserID(),
		SessionID:      curSession.ID(),
		EventID:        event.ID,
		Author:         event.Author,
		InvocationID:   event.InvocationID,
		Branch:         event.Branch,
		EventTimestamp: storedTSPG,
		Payload:        payloadJSON,
	}); err != nil {
		return fmt.Errorf("adkruntime: insert event: %w", err)
	}

	if _, err := txq.UpdateADKSessionState(ctx, sqlc.UpdateADKSessionStateParams{
		AppName:   curSession.AppName(),
		UserID:    curSession.UserID(),
		SessionID: curSession.ID(),
		State:     sessStateJSON,
		UpdatedAt: storedTSPG,
	}); err != nil {
		return fmt.Errorf("adkruntime: update session state: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("adkruntime: commit append event: %w", err)
	}

	if isLocal {
		var clonedEvent session.Event
		if err := json.Unmarshal(payloadJSON, &clonedEvent); err == nil {
			pgSess.appendLocal(&clonedEvent, event.Actions.StateDelta, storedTS)
		} else {
			pgSess.appendLocal(event, event.Actions.StateDelta, storedTS)
		}
	}
	return nil
}

func validateRequestedAuthConfigs(configs map[string]toolauth.Config) error {
	for callID, cfg := range configs {
		raw, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("requested auth config %q marshal failed: %w", callID, err)
		}
		var roundTripped toolauth.Config
		if err := json.Unmarshal(raw, &roundTripped); err != nil {
			return fmt.Errorf("requested auth config %q is invalid: %w", callID, err)
		}
	}
	return nil
}

func stripTempDeltaInPlace(event *session.Event) {
	if len(event.Actions.StateDelta) == 0 {
		return
	}
	for k := range event.Actions.StateDelta {
		if strings.HasPrefix(k, session.KeyPrefixTemp) {
			delete(event.Actions.StateDelta, k)
		}
	}
}

func extractStateDeltas(delta map[string]any) (appDelta, userDelta, sessionDelta map[string]any) {
	appDelta = make(map[string]any)
	userDelta = make(map[string]any)
	sessionDelta = make(map[string]any)
	for k, v := range delta {
		switch {
		case strings.HasPrefix(k, session.KeyPrefixApp):
			appDelta[strings.TrimPrefix(k, session.KeyPrefixApp)] = v
		case strings.HasPrefix(k, session.KeyPrefixUser):
			userDelta[strings.TrimPrefix(k, session.KeyPrefixUser)] = v
		case strings.HasPrefix(k, session.KeyPrefixTemp):
			continue
		default:
			sessionDelta[k] = v
		}
	}
	return appDelta, userDelta, sessionDelta
}

func mergeStates(appState, userState, sessionState map[string]any) map[string]any {
	merged := make(map[string]any, len(appState)+len(userState)+len(sessionState))
	for k, v := range sessionState {
		merged[k] = v
	}
	for k, v := range appState {
		merged[session.KeyPrefixApp+k] = v
	}
	for k, v := range userState {
		merged[session.KeyPrefixUser+k] = v
	}
	return merged
}

func loadAndMaybeUpdateAppState(ctx context.Context, txq *sqlc.Queries, appName string, delta map[string]any, ts pgtype.Timestamptz) (map[string]any, error) {
	var row sqlc.AdkAppState
	var err error
	if len(delta) > 0 {
		row, err = txq.GetADKAppStateForUpdate(ctx, appName)
	} else {
		row, err = txq.GetADKAppState(ctx, appName)
	}
	state := make(map[string]any)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("adkruntime: get app state: %w", err)
		}
	} else {
		state, err = unmarshalStateMap(row.State)
		if err != nil {
			return nil, fmt.Errorf("adkruntime: decode app state: %w", err)
		}
	}
	if len(delta) > 0 {
		maps.Copy(state, delta)
		raw, mErr := marshalStateMap(state)
		if mErr != nil {
			return nil, fmt.Errorf("adkruntime: marshal app state: %w", mErr)
		}
		if _, uErr := txq.UpsertADKAppState(ctx, sqlc.UpsertADKAppStateParams{
			AppName:   appName,
			State:     raw,
			UpdatedAt: ts,
		}); uErr != nil {
			return nil, fmt.Errorf("adkruntime: upsert app state: %w", uErr)
		}
	}
	return state, nil
}

func loadAndMaybeUpdateUserState(ctx context.Context, txq *sqlc.Queries, appName, userID string, delta map[string]any, ts pgtype.Timestamptz) (map[string]any, error) {
	var row sqlc.AdkUserState
	var err error
	if len(delta) > 0 {
		row, err = txq.GetADKUserStateForUpdate(ctx, sqlc.GetADKUserStateForUpdateParams{
			AppName: appName,
			UserID:  userID,
		})
	} else {
		row, err = txq.GetADKUserState(ctx, sqlc.GetADKUserStateParams{
			AppName: appName,
			UserID:  userID,
		})
	}
	state := make(map[string]any)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("adkruntime: get user state: %w", err)
		}
	} else {
		state, err = unmarshalStateMap(row.State)
		if err != nil {
			return nil, fmt.Errorf("adkruntime: decode user state: %w", err)
		}
	}
	if len(delta) > 0 {
		maps.Copy(state, delta)
		raw, mErr := marshalStateMap(state)
		if mErr != nil {
			return nil, fmt.Errorf("adkruntime: marshal user state: %w", mErr)
		}
		if _, uErr := txq.UpsertADKUserState(ctx, sqlc.UpsertADKUserStateParams{
			AppName:   appName,
			UserID:    userID,
			State:     raw,
			UpdatedAt: ts,
		}); uErr != nil {
			return nil, fmt.Errorf("adkruntime: upsert user state: %w", uErr)
		}
	}
	return state, nil
}

func fetchAppState(ctx context.Context, q *sqlc.Queries, appName string) (map[string]any, error) {
	row, err := q.GetADKAppState(ctx, appName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("adkruntime: fetch app state: %w", err)
	}
	return unmarshalStateMap(row.State)
}

func fetchUserState(ctx context.Context, q *sqlc.Queries, appName, userID string) (map[string]any, error) {
	row, err := q.GetADKUserState(ctx, sqlc.GetADKUserStateParams{
		AppName: appName,
		UserID:  userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("adkruntime: fetch user state: %w", err)
	}
	return unmarshalStateMap(row.State)
}

func decodeADKEvent(row sqlc.AdkEvent) (*session.Event, error) {
	var ev session.Event
	if err := json.Unmarshal(row.Payload, &ev); err != nil {
		return nil, fmt.Errorf("adkruntime: decode event %q: %w", row.EventID, err)
	}
	if ev.ID == "" {
		ev.ID = row.EventID
	}
	if ev.Author == "" {
		ev.Author = row.Author
	}
	if ev.InvocationID == "" {
		ev.InvocationID = row.InvocationID
	}
	if ev.Branch == "" {
		ev.Branch = row.Branch
	}
	return &ev, nil
}

func marshalStateMap(state map[string]any) (json.RawMessage, error) {
	if len(state) == 0 {
		return json.RawMessage(`{}`), nil
	}
	b, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func unmarshalStateMap(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// ============================================================================
// pgSession, pgState, pgEvents (ADK session.Session implementation)
// ============================================================================

type pgSession struct {
	mu        sync.RWMutex
	appName   string
	userID    string
	sessionID string
	state     map[string]any
	events    []*session.Event
	updatedAt time.Time
}

func newPGSession(appName, userID, sessionID string, state map[string]any, events []*session.Event, updatedAt time.Time) *pgSession {
	if state == nil {
		state = map[string]any{}
	}
	return &pgSession{
		appName:   appName,
		userID:    userID,
		sessionID: sessionID,
		state:     maps.Clone(state),
		events:    slices.Clone(events),
		updatedAt: updatedAt,
	}
}

func (s *pgSession) ID() string      { return s.sessionID }
func (s *pgSession) AppName() string { return s.appName }
func (s *pgSession) UserID() string  { return s.userID }

func (s *pgSession) State() session.State {
	return &pgState{s: s}
}

func (s *pgSession) Events() session.Events {
	return &pgEvents{s: s}
}

func (s *pgSession) LastUpdateTime() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.updatedAt
}

func (s *pgSession) appendLocal(event *session.Event, delta map[string]any, updatedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range delta {
		if !strings.HasPrefix(k, session.KeyPrefixTemp) {
			s.state[k] = v
		}
	}
	s.events = append(s.events, event)
	s.updatedAt = updatedAt
}

type pgState struct {
	s *pgSession
}

func (st *pgState) Get(key string) (any, error) {
	st.s.mu.RLock()
	defer st.s.mu.RUnlock()
	val, ok := st.s.state[key]
	if !ok {
		return nil, session.ErrStateKeyNotExist
	}
	return val, nil
}

func (st *pgState) Set(key string, val any) error {
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	st.s.state[key] = val
	return nil
}

func (st *pgState) All() iter.Seq2[string, any] {
	st.s.mu.RLock()
	snapshot := maps.Clone(st.s.state)
	st.s.mu.RUnlock()
	return func(yield func(string, any) bool) {
		for k, v := range snapshot {
			if !yield(k, v) {
				return
			}
		}
	}
}

type pgEvents struct {
	s *pgSession
}

func (e *pgEvents) All() iter.Seq[*session.Event] {
	e.s.mu.RLock()
	snapshot := slices.Clone(e.s.events)
	e.s.mu.RUnlock()
	return func(yield func(*session.Event) bool) {
		for _, ev := range snapshot {
			if !yield(ev) {
				return
			}
		}
	}
}

func (e *pgEvents) Len() int {
	e.s.mu.RLock()
	defer e.s.mu.RUnlock()
	return len(e.s.events)
}

func (e *pgEvents) At(i int) *session.Event {
	e.s.mu.RLock()
	defer e.s.mu.RUnlock()
	if i < 0 || i >= len(e.s.events) {
		return nil
	}
	return e.s.events[i]
}

// ============================================================================
// Vera Conversation History Projection Helpers
// ============================================================================

const defaultMaxRawHistoryMessages = 20

// PromptHistoryOptions configures how Vera conversation messages project into ADK genai.Content turns.
type PromptHistoryOptions struct {
	MaxRawMessages         int
	ExcludeTrailingVisitor bool
	CompactionSummary      string
}

// ProjectConversationMessages filters raw PostgreSQL conversation messages according to Vera's
// strict isolation invariants:
//  1. Optionally excludes a trailing visitor message (already queued as the active user turn).
//  2. Resets history cleanly at the latest metadata.event == "context_cleared" barrier.
//  3. Excludes private operator notes where metadata.visibility == "internal".
//  4. Omits empty/whitespace-only entries.
func ProjectConversationMessages(rows []sqlc.Message, excludeTrailingVisitor bool) []sqlc.Message {
	if len(rows) == 0 {
		return nil
	}

	window := rows
	if excludeTrailingVisitor && window[len(window)-1].Role == "visitor" {
		window = window[:len(window)-1]
	}

	if barrierIdx := lastContextClearBarrierIndex(window); barrierIdx >= 0 {
		window = window[barrierIdx+1:]
	}

	projected := make([]sqlc.Message, 0, len(window))
	for _, row := range window {
		if IsInternalNoteMeta(row.Metadata) {
			continue
		}
		if strings.TrimSpace(row.Content) == "" {
			continue
		}
		projected = append(projected, row)
	}
	return projected
}

// MessagesToContents maps pre-filtered Vera conversation rows into ADK *genai.Content turns.
func MessagesToContents(projected []sqlc.Message) []*genai.Content {
	out := make([]*genai.Content, 0, len(projected))
	for _, row := range projected {
		switch row.Role {
		case "visitor":
			out = append(out, genai.NewContentFromText(row.Content, genai.RoleUser))
		case "assistant":
			out = append(out, genai.NewContentFromText(row.Content, genai.RoleModel))
		case "operator":
			out = append(out, genai.NewContentFromText("[人工坐席回复] "+row.Content, genai.RoleModel))
		case "system":
			out = append(out, genai.NewContentFromText("[系统提示] "+row.Content, genai.RoleUser))
		}
	}
	return out
}

// BuildPromptContents projects Vera messages into ADK *genai.Content turns with optional
// sliding-window compaction for older turns.
func BuildPromptContents(rows []sqlc.Message, opts PromptHistoryOptions) []*genai.Content {
	projected := ProjectConversationMessages(rows, opts.ExcludeTrailingVisitor)
	if len(projected) == 0 {
		return nil
	}

	maxRaw := opts.MaxRawMessages
	if maxRaw <= 0 {
		maxRaw = defaultMaxRawHistoryMessages
	}

	out := make([]*genai.Content, 0, min(len(projected), maxRaw)+1)
	if len(projected) > maxRaw {
		older := projected[:len(projected)-maxRaw]
		projected = projected[len(projected)-maxRaw:]

		summary := strings.TrimSpace(opts.CompactionSummary)
		if summary == "" {
			var sb strings.Builder
			sb.WriteString("[Earlier conversation summary]\n")
			for _, m := range older {
				text := m.Content
				if runes := []rune(text); len(runes) > 120 {
					text = string(runes[:120]) + "..."
				}
				fmt.Fprintf(&sb, "- %s: %s\n", m.Role, text)
			}
			summary = sb.String()
		}
		out = append(out, genai.NewContentFromText(summary, genai.RoleUser))
	}

	out = append(out, MessagesToContents(projected)...)
	return out
}

// NewProjectedTurnSession creates an ephemeral in-memory ADK session.Service pre-seeded with
// projected PostgreSQL conversation turns.
//
// Intentional ADK Session Boundary in Vera v2:
//   - Main customer-support turns (/chat SSE, omnichannel webhooks, Eval Studio) treat Vera's
//     PostgreSQL `messages` table + `internal/runtimefence` as the single source of truth so
//     rapid follow-up preemption, operator replies, private internal-note isolation, and
//     non-destructive `context_cleared` barriers compose without split-brain dual writes.
//     Each turn executes ADK against this lightweight projected session.
//   - Protocol-native surfaces (/api/v1/adk/* REST, /api/v1/a2a/invoke, `vera adk` CLI)
//     use PGSessionService (`adk_sessions` / `adk_events`) directly.
func NewProjectedTurnSession(
	ctx context.Context,
	appName, userID, sessionID, agentName string,
	history []*genai.Content,
) (session.Service, session.Session, error) {
	resolvedApp := cmp.Or(strings.TrimSpace(appName), DefaultAppName)
	resolvedUser := cmp.Or(strings.TrimSpace(userID), "visitor")
	resolvedAgent := cmp.Or(strings.TrimSpace(agentName), "vera_support_agent")

	sessSvc := session.InMemoryService()
	created, err := sessSvc.Create(ctx, &session.CreateRequest{
		AppName:   resolvedApp,
		UserID:    resolvedUser,
		SessionID: strings.TrimSpace(sessionID),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("adkruntime: create projected turn session: %w", err)
	}

	for i, content := range history {
		if content == nil {
			continue
		}
		ev := session.NewEvent(ctx, fmt.Sprintf("hist-%d", i))
		ev.Content = content
		if content.Role == genai.RoleModel {
			ev.Author = resolvedAgent
		} else {
			ev.Author = "user"
		}
		if err := sessSvc.AppendEvent(ctx, created.Session, ev); err != nil {
			return nil, nil, fmt.Errorf("adkruntime: seed projected history event %d: %w", i, err)
		}
	}

	return sessSvc, created.Session, nil
}

// IsInternalNoteMeta returns true when message metadata marks an operator-only internal note.
func IsInternalNoteMeta(rawMeta []byte) bool {
	if len(rawMeta) == 0 {
		return false
	}
	var meta map[string]any
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return false
	}
	vis, _ := meta["visibility"].(string)
	return strings.EqualFold(strings.TrimSpace(vis), "internal")
}

// IsContextClearBarrierMeta returns true when message metadata marks a context clearance barrier.
func IsContextClearBarrierMeta(rawMeta []byte) bool {
	if len(rawMeta) == 0 {
		return false
	}
	var meta map[string]any
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return false
	}
	evt, _ := meta["event"].(string)
	return strings.EqualFold(strings.TrimSpace(evt), "context_cleared")
}

func lastContextClearBarrierIndex(rows []sqlc.Message) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if IsContextClearBarrierMeta(rows[i].Metadata) {
			return i
		}
	}
	return -1
}
