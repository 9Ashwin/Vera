-- name: UpsertFallbackRule :one
INSERT INTO fallback_rules (
    workspace_id, name, match_mode, keywords, response_text, menu_options, escalate_to_human, priority, enabled
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (workspace_id, name) DO UPDATE
SET match_mode = EXCLUDED.match_mode,
    keywords = EXCLUDED.keywords,
    response_text = EXCLUDED.response_text,
    menu_options = EXCLUDED.menu_options,
    escalate_to_human = EXCLUDED.escalate_to_human,
    priority = EXCLUDED.priority,
    enabled = EXCLUDED.enabled,
    updated_at = NOW()
RETURNING *;

-- name: ListFallbackRules :many
SELECT * FROM fallback_rules
WHERE workspace_id = $1
ORDER BY priority ASC, created_at ASC;

-- name: ListEnabledFallbackRules :many
SELECT * FROM fallback_rules
WHERE workspace_id = $1 AND enabled = TRUE
ORDER BY priority ASC, created_at ASC;

-- name: ToggleFallbackRule :one
UPDATE fallback_rules
SET enabled = $3,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: IncrementFallbackRuleHit :exec
UPDATE fallback_rules
SET hit_count = hit_count + 1,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2;

-- name: SumFallbackHits :one
SELECT COALESCE(SUM(hit_count), 0)::bigint AS total_hits
FROM fallback_rules
WHERE workspace_id = $1;

-- name: UpsertMessageFeedback :one
INSERT INTO message_feedback (
    workspace_id, conversation_id, message_id, visitor_id, rating, reason
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (message_id) DO UPDATE
SET rating = EXCLUDED.rating,
    reason = EXCLUDED.reason,
    status = 'open',
    updated_at = NOW()
RETURNING *;

-- name: ListMessageFeedback :many
SELECT
    f.id,
    f.workspace_id,
    f.conversation_id,
    f.message_id,
    f.visitor_id,
    f.rating,
    f.reason,
    f.status,
    f.reviewed_by,
    f.created_at,
    f.updated_at,
    m.content AS assistant_content,
    m.metadata AS assistant_metadata
FROM message_feedback f
JOIN messages m ON m.id = f.message_id
WHERE f.workspace_id = $1
  AND ($2::text = '' OR f.rating = $2)
  AND ($3::text = '' OR f.status = $3)
ORDER BY f.created_at DESC
LIMIT $4;

-- name: UpdateMessageFeedbackStatus :one
UPDATE message_feedback
SET status = $3,
    reviewed_by = $4,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: CountFeedbackStats :one
SELECT
    COUNT(*)::bigint AS total_feedback,
    COUNT(*) FILTER (WHERE rating = 'up')::bigint AS positive_feedback,
    COUNT(*) FILTER (WHERE rating = 'down')::bigint AS negative_feedback,
    COUNT(*) FILTER (WHERE rating = 'down' AND status = 'open')::bigint AS open_badcases
FROM message_feedback
WHERE workspace_id = $1;

-- name: ListWorkspaceOperators :many
SELECT id, workspace_id, email, name, role, is_active, created_at
FROM operators
WHERE workspace_id = $1 AND is_active = TRUE
ORDER BY name ASC;

-- name: GetMessageByID :one
SELECT * FROM messages
WHERE workspace_id = $1 AND id = $2
LIMIT 1;
