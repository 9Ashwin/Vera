package adkruntime

import (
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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool/toolauth"
)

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
