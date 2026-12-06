package adkruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/adk/v2/platform"
	"google.golang.org/adk/v2/session"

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
