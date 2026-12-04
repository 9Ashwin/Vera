package channel

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	OutboxStatusPending    = "pending"
	OutboxStatusProcessing = "processing"
	OutboxStatusSent       = "sent"
	OutboxStatusDead       = "dead"
)

const (
	defaultOutboxLeaseDuration  = 30 * time.Second
	defaultOutboxBaseBackoff    = 5 * time.Second
	defaultOutboxMaxBackoff     = 5 * time.Minute
	defaultOutboxMaxAttempts    = int32(5)
	defaultOutboxBatchSize      = int32(20)
	defaultOutboxListLimit      = int32(50)
	maxOutboxListLimit          = int32(500)
	defaultOutboxWorkerInterval = 2 * time.Second
)

// ChannelResolver resolves channel configuration and type for an outbox item before dispatch.
type ChannelResolver interface {
	ResolveChannel(ctx context.Context, workspaceID, channelID pgtype.UUID) (ChannelConfig, string, error)
}

// QueriesChannelResolver implements ChannelResolver directly on top of *sqlc.Queries.
type QueriesChannelResolver struct {
	queries *sqlc.Queries
}

// NewQueriesChannelResolver creates a ChannelResolver backed by sqlc.Queries.GetChannelByID.
func NewQueriesChannelResolver(queries *sqlc.Queries) *QueriesChannelResolver {
	return &QueriesChannelResolver{queries: queries}
}

// ResolveChannel loads the channel row, validates workspace ownership and active status,
// and parses its JSON config into ChannelConfig.
func (r *QueriesChannelResolver) ResolveChannel(ctx context.Context, workspaceID, channelID pgtype.UUID) (ChannelConfig, string, error) {
	if r.queries == nil {
		return ChannelConfig{}, "", errors.New("channel resolver queries is nil")
	}
	ch, err := r.queries.GetChannelByID(ctx, channelID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ChannelConfig{}, "", NewNonRetryableError("channel_not_found", 404, err)
		}
		return ChannelConfig{}, "", fmt.Errorf("get channel %v: %w", channelID.Bytes, err)
	}
	if workspaceID.Valid && ch.WorkspaceID.Valid && ch.WorkspaceID.Bytes != workspaceID.Bytes {
		return ChannelConfig{}, "", NewNonRetryableError("channel_workspace_mismatch", 403, errors.New("channel does not belong to workspace"))
	}
	if status := strings.ToLower(strings.TrimSpace(ch.Status)); status != "" && status != "active" {
		return ChannelConfig{}, "", NewNonRetryableError("channel_inactive", 403, fmt.Errorf("channel status is %q", ch.Status))
	}
	cfg, err := ParseChannelConfig(ch.Config)
	if err != nil {
		return ChannelConfig{}, "", NewNonRetryableError("invalid_channel_config", 400, err)
	}
	return cfg, ch.Kind, nil
}

// EnqueueInput describes an outbound channel message to enqueue durably.
type EnqueueInput struct {
	WorkspaceID    pgtype.UUID
	ChannelID      pgtype.UUID
	ConversationID pgtype.UUID
	MessageID      pgtype.UUID
	ChannelType    string
	ExternalUserID string
	IdempotencyKey string
	Payload        json.RawMessage
	MaxAttempts    int32
}

// ProcessStats reports the counts of outbox items handled during one ProcessOnce call.
type ProcessStats struct {
	Claimed     int
	Sent        int
	Rescheduled int
	Dead        int
}

// OutboxOption customizes OutboxService behavior.
type OutboxOption func(*OutboxService)

// WithLeaseDuration sets how long a claimed outbox row remains locked before becoming re-claimable.
func WithLeaseDuration(d time.Duration) OutboxOption {
	return func(s *OutboxService) {
		if d > 0 {
			s.leaseDuration = d
		}
	}
}

// WithBackoff configures exponential retry backoff bounds (base * 2^(attempts-1), capped at maxBackoff).
func WithBackoff(base, maxBackoff time.Duration) OutboxOption {
	return func(s *OutboxService) {
		if base > 0 {
			s.baseBackoff = base
		}
		if maxBackoff > 0 {
			s.maxBackoff = maxBackoff
		}
	}
}

// WithDefaultMaxAttempts configures the default retry limit when EnqueueInput.MaxAttempts <= 0.
func WithDefaultMaxAttempts(maxAttempts int32) OutboxOption {
	return func(s *OutboxService) {
		if maxAttempts > 0 {
			s.defaultMaxAttempts = maxAttempts
		}
	}
}

// WithWorkerBatchSize configures the batch size claimed per polling tick in StartWorker.
func WithWorkerBatchSize(batchSize int32) OutboxOption {
	return func(s *OutboxService) {
		if batchSize > 0 {
			s.workerBatchSize = batchSize
		}
	}
}

// WithWorkerChannelType restricts StartWorker polling ticks to a specific channel_type.
// When empty (default), StartWorker claims due rows only for channel types registered in its Registry.
func WithWorkerChannelType(channelType string) OutboxOption {
	return func(s *OutboxService) {
		s.workerChannelType = strings.TrimSpace(channelType)
	}
}

// WithClock overrides the time source used for backoff scheduling (primarily for tests).
func WithClock(now func() time.Time) OutboxOption {
	return func(s *OutboxService) {
		if now != nil {
			s.now = now
		}
	}
}

// OutboxService provides idempotent enqueueing, SKIP LOCKED batch dispatch, exponential backoff retries,
// dead-lettering, and workspace outbox inspection backed strictly by PostgreSQL via sqlc.Queries.
type OutboxService struct {
	queries            *sqlc.Queries
	registry           *Registry
	resolver           ChannelResolver
	leaseDuration      time.Duration
	baseBackoff        time.Duration
	maxBackoff         time.Duration
	defaultMaxAttempts int32
	workerBatchSize    int32
	workerChannelType  string
	now                func() time.Time
	wg                 sync.WaitGroup
}

// NewOutboxService creates an OutboxService.
func NewOutboxService(queries *sqlc.Queries, registry *Registry, resolver ChannelResolver, opts ...OutboxOption) *OutboxService {
	if resolver == nil && queries != nil {
		resolver = NewQueriesChannelResolver(queries)
	}
	s := &OutboxService{
		queries:            queries,
		registry:           registry,
		resolver:           resolver,
		leaseDuration:      defaultOutboxLeaseDuration,
		baseBackoff:        defaultOutboxBaseBackoff,
		maxBackoff:         defaultOutboxMaxBackoff,
		defaultMaxAttempts: defaultOutboxMaxAttempts,
		workerBatchSize:    defaultOutboxBatchSize,
		now:                time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// MarshalOutboundPayload serializes an OutboundMessage into JSON suitable for EnqueueInput.Payload.
func MarshalOutboundPayload(msg OutboundMessage) (json.RawMessage, error) {
	raw, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("marshal outbound payload: %w", err)
	}
	return json.RawMessage(raw), nil
}

// UnmarshalOutboundPayload parses an outbox JSON payload into an OutboundMessage,
// accepting both canonical OutboundMessage fields and simplified {"content"/"message"} fields.
func UnmarshalOutboundPayload(raw json.RawMessage, fallbackExternalUserID string) (OutboundMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return OutboundMessage{}, NewNonRetryableError("empty_outbox_payload", 400, ErrEmptyMessage)
	}

	var msg OutboundMessage
	if err := json.Unmarshal(trimmed, &msg); err != nil {
		return OutboundMessage{}, NewNonRetryableError("invalid_outbox_payload", 400, err)
	}

	if strings.TrimSpace(msg.Text) == "" {
		var fallback struct {
			Content string `json:"content"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(trimmed, &fallback); err == nil {
			msg.Text = strings.TrimSpace(cmp.Or(fallback.Content, fallback.Message))
		}
	}
	msg.Text = strings.TrimSpace(msg.Text)
	msg.ExternalUserID = cmp.Or(strings.TrimSpace(msg.ExternalUserID), strings.TrimSpace(fallbackExternalUserID))
	msg.ContentType = cmp.Or(strings.TrimSpace(msg.ContentType), "text")
	if msg.Text == "" {
		return OutboundMessage{}, NewNonRetryableError("empty_outbox_text", 400, ErrEmptyMessage)
	}
	return msg, nil
}

// Enqueue inserts a new outbox message idempotently by IdempotencyKey.
// Returns (row, true, nil) when newly inserted, or (existing, false, nil) if IdempotencyKey already exists.
func (s *OutboxService) Enqueue(ctx context.Context, in EnqueueInput) (sqlc.ChannelMessageOutbox, bool, error) {
	if s.queries == nil {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox service queries is nil")
	}
	if !in.WorkspaceID.Valid {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox enqueue requires valid workspace_id")
	}
	if !in.ChannelID.Valid {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox enqueue requires valid channel_id")
	}
	channelType := strings.TrimSpace(in.ChannelType)
	if channelType == "" {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox enqueue requires channel_type")
	}
	extUserID := strings.TrimSpace(in.ExternalUserID)
	if extUserID == "" {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox enqueue requires external_user_id")
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey == "" {
		return sqlc.ChannelMessageOutbox{}, false, errors.New("outbox enqueue requires idempotency_key")
	}

	maxAttempts := in.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = s.defaultMaxAttempts
	}
	payload := in.Payload
	if len(bytes.TrimSpace(payload)) == 0 {
		payload = json.RawMessage(`{}`)
	}

	row, err := s.queries.EnqueueChannelOutboxMessage(ctx, sqlc.EnqueueChannelOutboxMessageParams{
		WorkspaceID:    in.WorkspaceID,
		ChannelID:      in.ChannelID,
		ConversationID: in.ConversationID,
		MessageID:      in.MessageID,
		ChannelType:    channelType,
		ExternalUserID: extUserID,
		IdempotencyKey: idemKey,
		Payload:        payload,
		MaxAttempts:    maxAttempts,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			existing, getErr := s.queries.GetChannelOutboxByIdempotencyKey(ctx, idemKey)
			if getErr != nil {
				return sqlc.ChannelMessageOutbox{}, false, fmt.Errorf("fetch existing outbox by idempotency_key: %w", getErr)
			}
			return existing, false, nil
		}
		return sqlc.ChannelMessageOutbox{}, false, fmt.Errorf("enqueue channel outbox: %w", err)
	}
	return row, true, nil
}

// ProcessOnce claims up to batchSize ready outbox rows using FOR UPDATE SKIP LOCKED
// and dispatches each item via the configured ChannelResolver and Adapter Registry.
func (s *OutboxService) ProcessOnce(ctx context.Context, channelType string, batchSize int32) (ProcessStats, error) {
	if s.queries == nil {
		return ProcessStats{}, errors.New("outbox service queries is nil")
	}
	if s.registry == nil {
		return ProcessStats{}, errors.New("outbox service registry is nil")
	}
	if s.resolver == nil {
		return ProcessStats{}, errors.New("outbox service resolver is nil")
	}
	if batchSize <= 0 {
		batchSize = defaultOutboxBatchSize
	}

	leaseSeconds := max(int32(s.leaseDuration.Seconds()), 1)
	items, err := s.queries.ClaimChannelOutboxBatch(ctx, sqlc.ClaimChannelOutboxBatchParams{
		LeaseSeconds: leaseSeconds,
		ChannelType:  strings.TrimSpace(channelType),
		BatchLimit:   batchSize,
	})
	if err != nil {
		return ProcessStats{}, fmt.Errorf("claim channel outbox batch: %w", err)
	}

	stats := ProcessStats{
		Claimed: len(items),
	}
	for _, item := range items {
		sendErr := s.dispatchItem(ctx, item)
		if sendErr == nil {
			if _, err := s.queries.MarkChannelOutboxSent(ctx, item.ID); err != nil {
				return stats, fmt.Errorf("mark outbox %v sent: %w", item.ID.Bytes, err)
			}
			stats.Sent++
			continue
		}

		errText := truncateError(sendErr.Error())
		if IsNonRetryable(sendErr) || item.Attempts >= item.MaxAttempts {
			if _, err := s.queries.MarkChannelOutboxDead(ctx, sqlc.MarkChannelOutboxDeadParams{
				ID:        item.ID,
				LastError: errText,
			}); err != nil {
				return stats, fmt.Errorf("mark outbox %v dead: %w", item.ID.Bytes, err)
			}
			stats.Dead++
			continue
		}

		nextAt := s.now().UTC().Add(s.backoffForAttempt(item.Attempts))
		if _, err := s.queries.RescheduleChannelOutbox(ctx, sqlc.RescheduleChannelOutboxParams{
			ID:            item.ID,
			NextAttemptAt: pgtype.Timestamptz{Time: nextAt, Valid: true},
			LastError:     errText,
		}); err != nil {
			return stats, fmt.Errorf("reschedule outbox %v: %w", item.ID.Bytes, err)
		}
		stats.Rescheduled++
	}

	return stats, nil
}

func (s *OutboxService) dispatchItem(ctx context.Context, item sqlc.ChannelMessageOutbox) error {
	cfg, resolvedType, err := s.resolver.ResolveChannel(ctx, item.WorkspaceID, item.ChannelID)
	if err != nil {
		return err
	}
	adapterType := cmp.Or(strings.TrimSpace(resolvedType), strings.TrimSpace(item.ChannelType))
	adapter, ok := s.registry.Get(adapterType)
	if !ok {
		return NewNonRetryableError("adapter_not_found", 400, fmt.Errorf("%w: %s", ErrAdapterNotFound, adapterType))
	}
	outMsg, err := UnmarshalOutboundPayload(item.Payload, item.ExternalUserID)
	if err != nil {
		return err
	}
	return adapter.Send(ctx, cfg, outMsg)
}

func (s *OutboxService) backoffForAttempt(attempts int32) time.Duration {
	delay := s.baseBackoff
	if delay <= 0 {
		delay = defaultOutboxBaseBackoff
	}
	maxDelay := s.maxBackoff
	if maxDelay <= 0 {
		maxDelay = defaultOutboxMaxBackoff
	}
	if delay >= maxDelay {
		return maxDelay
	}
	steps := max(int(attempts)-1, 0)
	for range steps {
		if delay >= maxDelay/2 {
			return maxDelay
		}
		delay *= 2
	}
	return min(delay, maxDelay)
}

// StartWorker launches a background polling goroutine that dispatches pending outbox messages
// every interval until ctx is canceled.
func (s *OutboxService) StartWorker(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultOutboxWorkerInterval
	}
	s.wg.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runWorkerTick(ctx)
			}
		}
	})
}

func (s *OutboxService) runWorkerTick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("recovered panic in channel outbox worker", "panic", r)
		}
	}()
	if s.workerChannelType != "" {
		if _, err := s.ProcessOnce(ctx, s.workerChannelType, s.workerBatchSize); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("channel outbox worker tick failed", "channel_type", s.workerChannelType, "error", err)
		}
		return
	}
	if s.registry != nil {
		for _, chType := range s.registry.Types() {
			if ctx.Err() != nil {
				return
			}
			if _, err := s.ProcessOnce(ctx, chType, s.workerBatchSize); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("channel outbox worker tick failed", "channel_type", chType, "error", err)
			}
		}
		return
	}
	if _, err := s.ProcessOnce(ctx, "", s.workerBatchSize); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("channel outbox worker tick failed", "error", err)
	}
}

// Wait blocks until all background worker goroutines started via StartWorker have exited.
func (s *OutboxService) Wait() {
	s.wg.Wait()
}

// ListByWorkspace lists outbox rows for a workspace, optionally filtered by status.
func (s *OutboxService) ListByWorkspace(ctx context.Context, workspaceID pgtype.UUID, status string, limit int32) ([]sqlc.ChannelMessageOutbox, error) {
	if s.queries == nil {
		return nil, errors.New("outbox service queries is nil")
	}
	if limit <= 0 {
		limit = defaultOutboxListLimit
	}
	limit = min(limit, maxOutboxListLimit)

	rows, err := s.queries.ListChannelOutboxByWorkspace(ctx, sqlc.ListChannelOutboxByWorkspaceParams{
		WorkspaceID: workspaceID,
		Status:      strings.TrimSpace(status),
		PageLimit:   limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list channel outbox by workspace: %w", err)
	}
	return rows, nil
}

// StatsByWorkspace returns outbox counts keyed by status for a workspace.
func (s *OutboxService) StatsByWorkspace(ctx context.Context, workspaceID pgtype.UUID) (map[string]int64, error) {
	if s.queries == nil {
		return nil, errors.New("outbox service queries is nil")
	}
	rows, err := s.queries.CountChannelOutboxByWorkspaceStatus(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("count channel outbox by workspace status: %w", err)
	}
	counts := map[string]int64{
		OutboxStatusPending:    0,
		OutboxStatusProcessing: 0,
		OutboxStatusSent:       0,
		OutboxStatusDead:       0,
	}
	for _, row := range rows {
		counts[row.Status] = row.Count
	}
	return counts, nil
}

// RetryDead resets a dead-lettered outbox row back to pending with attempts=0 for immediate re-dispatch.
func (s *OutboxService) RetryDead(ctx context.Context, workspaceID, outboxID pgtype.UUID) (sqlc.ChannelMessageOutbox, error) {
	if s.queries == nil {
		return sqlc.ChannelMessageOutbox{}, errors.New("outbox service queries is nil")
	}
	row, err := s.queries.RetryDeadChannelOutbox(ctx, sqlc.RetryDeadChannelOutboxParams{
		ID:          outboxID,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return sqlc.ChannelMessageOutbox{}, fmt.Errorf("retry dead channel outbox: %w", err)
	}
	return row, nil
}
