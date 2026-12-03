package runtimefence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/9Ashwin/vera/internal/db/sqlc"
)

var (
	// ErrConversationDeleted indicates the target conversation no longer exists or is in a deleted/archived state.
	ErrConversationDeleted = errors.New("runtime fence rejected: conversation deleted")
	// ErrFenceSuperseded indicates a newer runtime generation has superseded this token.
	ErrFenceSuperseded = errors.New("runtime fence rejected: generation superseded")
	// ErrFenceTombstoned indicates the runtime fence was explicitly tombstoned (e.g. canceled/handoff/cleared).
	ErrFenceTombstoned = errors.New("runtime fence rejected: fence tombstoned")
	// ErrContextCleared indicates conversations.context_cleared_at advanced past the token's watermark.
	ErrContextCleared = errors.New("runtime fence rejected: conversation context cleared")
	// ErrFenceMissing indicates the fence token is invalid or no fence row exists for the conversation.
	ErrFenceMissing = errors.New("runtime fence rejected: fence missing")
)

// Token represents an acquired runtime persistence fence bound to a single
// conversation generation and context-clearance watermark.
type Token struct {
	WorkspaceID             pgtype.UUID
	ConversationID          pgtype.UUID
	GenerationID            int64
	RunID                   string
	ContextClearedWatermark pgtype.Timestamptz
}

// Valid reports whether the token carries valid workspace/conversation IDs and a positive generation.
func (t Token) Valid() bool {
	return t.WorkspaceID.Valid && t.ConversationID.Valid && t.GenerationID > 0
}

type tokenContextKey struct{}

// WithContext attaches a valid fence token to ctx.
func WithContext(ctx context.Context, token Token) context.Context {
	if ctx == nil || !token.Valid() {
		return ctx
	}
	return context.WithValue(ctx, tokenContextKey{}, token)
}

// FromContext extracts a valid fence token from ctx, if present.
func FromContext(ctx context.Context) (Token, bool) {
	if ctx == nil {
		return Token{}, false
	}
	token, ok := ctx.Value(tokenContextKey{}).(Token)
	return token, ok && token.Valid()
}

// Service manages PostgreSQL-backed runtime persistence fences using sqlc queries.
type Service struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	noop    bool
	noopGen atomic.Int64
}

// New creates a PostgreSQL-backed runtime fence service.
// If queries is nil and pool is non-nil, queries is initialized from pool.
func New(pool *pgxpool.Pool, queries *sqlc.Queries) *Service {
	if queries == nil && pool != nil {
		queries = sqlc.New(pool)
	}
	return &Service{
		pool:    pool,
		queries: queries,
	}
}

// NewNoop creates an in-memory no-op fence service for non-DB unit tests.
func NewNoop() *Service {
	return &Service{noop: true}
}

// Acquire registers or increments the conversation's runtime fence generation
// and snapshots its current context_cleared_at watermark.
func (s *Service) Acquire(ctx context.Context, workspaceID, conversationID pgtype.UUID, runID string) (Token, error) {
	if s == nil || s.noop {
		gen := int64(1)
		if s != nil {
			gen = s.noopGen.Add(1)
		}
		return Token{
			WorkspaceID:    workspaceID,
			ConversationID: conversationID,
			GenerationID:   gen,
			RunID:          runID,
		}, nil
	}
	if !workspaceID.Valid || !conversationID.Valid {
		return Token{}, ErrFenceMissing
	}
	if s.queries == nil {
		return Token{}, fmt.Errorf("runtime fence service missing sqlc queries")
	}

	row, err := s.queries.RegisterRuntimeFence(ctx, sqlc.RegisterRuntimeFenceParams{
		WorkspaceID: workspaceID,
		ID:          conversationID,
		RunID:       runID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Token{}, ErrConversationDeleted
		}
		return Token{}, fmt.Errorf("register runtime fence: %w", err)
	}

	return Token{
		WorkspaceID:             row.WorkspaceID,
		ConversationID:          row.ConversationID,
		GenerationID:            row.GenerationID,
		RunID:                   row.RunID,
		ContextClearedWatermark: row.ContextClearedWatermark,
	}, nil
}

// Verify checks without acquiring a row lock that token is still active, not superseded,
// not tombstoned, belongs to an existing valid conversation, and has not been invalidated
// by a context clearance barrier.
func (s *Service) Verify(ctx context.Context, token Token) error {
	if s == nil || s.noop {
		return nil
	}
	if !token.Valid() {
		return ErrFenceMissing
	}
	if s.queries == nil {
		return fmt.Errorf("runtime fence service missing sqlc queries")
	}

	row, err := s.queries.VerifyRuntimeFence(ctx, sqlc.VerifyRuntimeFenceParams{
		WorkspaceID:    token.WorkspaceID,
		ConversationID: token.ConversationID,
		GenerationID:   token.GenerationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return diagnoseViolation(ctx, s.queries, token)
		}
		return fmt.Errorf("verify runtime fence: %w", err)
	}

	return validateVerifiedRow(token, row.Status, row.GenerationID, row.ConversationStatus, row.ContextClearedAt)
}

// Tombstone marks the conversation's fence as tombstoned and advances its generation
// so any in-flight run holding a previous token is rejected.
func (s *Service) Tombstone(ctx context.Context, workspaceID, conversationID pgtype.UUID) error {
	if s == nil || s.noop {
		return nil
	}
	if !workspaceID.Valid || !conversationID.Valid {
		return ErrFenceMissing
	}
	if s.queries == nil {
		return fmt.Errorf("runtime fence service missing sqlc queries")
	}

	_, err := s.queries.TombstoneRuntimeFence(ctx, sqlc.TombstoneRuntimeFenceParams{
		WorkspaceID: workspaceID,
		ID:          conversationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConversationDeleted
		}
		return fmt.Errorf("tombstone runtime fence: %w", err)
	}
	return nil
}

// GuardTx begins a PostgreSQL transaction, locks and verifies the runtime fence row
// with FOR SHARE, validates all persistence invariants, executes fn within the same
// transaction, and commits. Any invariant failure or callback error rolls back the transaction.
func (s *Service) GuardTx(ctx context.Context, token Token, fn func(q *sqlc.Queries) error) error {
	if s == nil || s.noop {
		if fn == nil {
			return nil
		}
		var q *sqlc.Queries
		if s != nil {
			q = s.queries
		}
		return fn(q)
	}
	if !token.Valid() {
		return ErrFenceMissing
	}
	if s.pool == nil || s.queries == nil {
		return fmt.Errorf("runtime fence service requires pgxpool and sqlc queries for GuardTx")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin guarded tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.queries.WithTx(tx)
	row, err := qtx.LockAndVerifyRuntimeFence(ctx, sqlc.LockAndVerifyRuntimeFenceParams{
		WorkspaceID:    token.WorkspaceID,
		ConversationID: token.ConversationID,
		GenerationID:   token.GenerationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return diagnoseViolation(ctx, qtx, token)
		}
		return fmt.Errorf("lock and verify runtime fence: %w", err)
	}

	if err := validateVerifiedRow(token, row.Status, row.GenerationID, row.ConversationStatus, row.ContextClearedAt); err != nil {
		return err
	}

	if fn != nil {
		if err := fn(qtx); err != nil {
			return err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit guarded tx: %w", err)
	}
	return nil
}

func validateVerifiedRow(token Token, fenceStatus string, generationID int64, convStatus string, convClearedAt pgtype.Timestamptz) error {
	if strings.EqualFold(strings.TrimSpace(fenceStatus), "tombstoned") {
		return ErrFenceTombstoned
	}
	if generationID != token.GenerationID {
		return ErrFenceSuperseded
	}
	if !isConversationStatusValid(convStatus) {
		return ErrConversationDeleted
	}
	if contextClearedAdvanced(convClearedAt, token.ContextClearedWatermark) {
		return ErrContextCleared
	}
	return nil
}

func diagnoseViolation(ctx context.Context, q *sqlc.Queries, token Token) error {
	conv, err := q.CheckConversationExistsInWorkspace(ctx, sqlc.CheckConversationExistsInWorkspaceParams{
		ID:          token.ConversationID,
		WorkspaceID: token.WorkspaceID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConversationDeleted
		}
		return fmt.Errorf("check conversation existence: %w", err)
	}
	if !isConversationStatusValid(conv.Status) {
		return ErrConversationDeleted
	}

	fence, err := q.GetRuntimeFence(ctx, sqlc.GetRuntimeFenceParams{
		WorkspaceID:    token.WorkspaceID,
		ConversationID: token.ConversationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrFenceMissing
		}
		return fmt.Errorf("get runtime fence: %w", err)
	}

	// Check tombstoned BEFORE generation mismatch because TombstoneRuntimeFence also increments generation_id.
	if strings.EqualFold(strings.TrimSpace(fence.Status), "tombstoned") || fence.TombstonedAt.Valid {
		return ErrFenceTombstoned
	}
	if fence.GenerationID != token.GenerationID {
		return ErrFenceSuperseded
	}
	if contextClearedAdvanced(conv.ContextClearedAt, token.ContextClearedWatermark) ||
		!sameTimestamptz(conv.ContextClearedAt, fence.ContextClearedWatermark) {
		return ErrContextCleared
	}
	return ErrFenceSuperseded
}

func isConversationStatusValid(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "deleted", "archived":
		return false
	default:
		return true
	}
}

func contextClearedAdvanced(current, watermark pgtype.Timestamptz) bool {
	if !current.Valid {
		return false
	}
	if !watermark.Valid {
		return true
	}
	return current.Time.After(watermark.Time)
}

func sameTimestamptz(a, b pgtype.Timestamptz) bool {
	if !a.Valid && !b.Valid {
		return true
	}
	if a.Valid != b.Valid {
		return false
	}
	return a.Time.Equal(b.Time)
}
