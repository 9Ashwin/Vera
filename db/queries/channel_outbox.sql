-- Durable Channel Message Outbox, Inbound Deduplication, & Sync Cursor Queries

-- ============================================================================
-- Channel Message Outbox
-- ============================================================================

-- name: EnqueueChannelOutboxMessage :one
INSERT INTO channel_message_outbox (
    workspace_id, channel_id, conversation_id, message_id,
    channel_type, external_user_id, idempotency_key, payload, max_attempts
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at;

-- name: GetChannelOutboxByID :one
SELECT id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at
FROM channel_message_outbox
WHERE id = $1 AND workspace_id = $2;

-- name: GetChannelOutboxByIdempotencyKey :one
SELECT id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at
FROM channel_message_outbox
WHERE idempotency_key = $1;

-- name: ClaimChannelOutboxBatch :many
WITH claimed AS (
    SELECT id
    FROM channel_message_outbox
    WHERE (
        (status = 'pending' AND next_attempt_at <= NOW())
        OR (status = 'processing' AND locked_until IS NOT NULL AND locked_until <= NOW())
    )
      AND (sqlc.arg(channel_type)::text = '' OR channel_type = sqlc.arg(channel_type)::text)
    ORDER BY next_attempt_at ASC, created_at ASC
    LIMIT sqlc.arg(batch_limit)::int
    FOR UPDATE SKIP LOCKED
)
UPDATE channel_message_outbox o
SET status = 'processing',
    attempts = o.attempts + 1,
    locked_until = NOW() + (sqlc.arg(lease_seconds)::int * INTERVAL '1 second'),
    updated_at = NOW()
FROM claimed
WHERE o.id = claimed.id
RETURNING o.id, o.workspace_id, o.channel_id, o.conversation_id, o.message_id, o.channel_type, o.external_user_id, o.idempotency_key, o.payload, o.status, o.attempts, o.max_attempts, o.next_attempt_at, o.locked_until, o.last_error, o.sent_at, o.created_at, o.updated_at;

-- name: MarkChannelOutboxSent :one
UPDATE channel_message_outbox
SET status = 'sent',
    sent_at = NOW(),
    locked_until = NULL,
    last_error = '',
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at;

-- name: RescheduleChannelOutbox :one
UPDATE channel_message_outbox
SET status = 'pending',
    next_attempt_at = $2,
    locked_until = NULL,
    last_error = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at;

-- name: MarkChannelOutboxDead :one
UPDATE channel_message_outbox
SET status = 'dead',
    locked_until = NULL,
    last_error = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at;

-- name: RetryDeadChannelOutbox :one
UPDATE channel_message_outbox
SET status = 'pending',
    attempts = 0,
    next_attempt_at = NOW(),
    locked_until = NULL,
    last_error = '',
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2 AND status = 'dead'
RETURNING id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at;

-- name: ListChannelOutboxByWorkspace :many
SELECT id, workspace_id, channel_id, conversation_id, message_id, channel_type, external_user_id, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, locked_until, last_error, sent_at, created_at, updated_at
FROM channel_message_outbox
WHERE workspace_id = $1
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
ORDER BY created_at DESC
LIMIT sqlc.arg(page_limit)::int;

-- name: CountChannelOutboxByWorkspaceStatus :many
SELECT status, COUNT(*)::bigint AS count
FROM channel_message_outbox
WHERE workspace_id = $1
GROUP BY status;

-- ============================================================================
-- Channel Inbound Deduplication
-- ============================================================================

-- name: InsertChannelInboundDedup :execrows
INSERT INTO channel_inbound_dedup (channel_id, external_event_id)
VALUES ($1, $2)
ON CONFLICT (channel_id, external_event_id) DO NOTHING;

-- name: PruneChannelInboundDedup :execrows
DELETE FROM channel_inbound_dedup
WHERE received_at < $1;

-- ============================================================================
-- Channel Sync Cursors
-- ============================================================================

-- name: GetChannelSyncCursor :one
SELECT channel_id, cursor_value, updated_at
FROM channel_sync_cursors
WHERE channel_id = $1;

-- name: UpsertChannelSyncCursor :one
INSERT INTO channel_sync_cursors (channel_id, cursor_value, updated_at)
VALUES ($1, $2, NOW())
ON CONFLICT (channel_id) DO UPDATE SET
    cursor_value = EXCLUDED.cursor_value,
    updated_at = NOW()
RETURNING channel_id, cursor_value, updated_at;
