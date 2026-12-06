-- name: CreateConversation :one
INSERT INTO conversations (workspace_id, visitor_id, status, verified_state, session_state)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, workspace_id, visitor_id, status, assigned_operator_id, verified_state, session_state, created_at, updated_at, channel_kind, skill_group_slug, snoozed_until, tags, context_cleared_at, embed_channel_id, active_adk_session_id;

-- name: GetConversationByID :one
SELECT id, workspace_id, visitor_id, status, assigned_operator_id, verified_state, session_state, created_at, updated_at, channel_kind, skill_group_slug, snoozed_until, tags, context_cleared_at, embed_channel_id, active_adk_session_id
FROM conversations
WHERE id = $1 AND workspace_id = $2;

-- name: ListConversationsByVisitor :many
SELECT id, workspace_id, visitor_id, status, assigned_operator_id, verified_state, session_state, created_at, updated_at, channel_kind, skill_group_slug, snoozed_until, tags, context_cleared_at, embed_channel_id, active_adk_session_id
FROM conversations
WHERE workspace_id = $1 AND visitor_id = $2
ORDER BY updated_at DESC
LIMIT $3;

-- name: ListConversationsByWorkspace :many
SELECT c.id, c.workspace_id, c.visitor_id, c.status, c.assigned_operator_id, c.verified_state, c.session_state, c.channel_kind, c.skill_group_slug, c.snoozed_until, c.tags, c.context_cleared_at, c.active_adk_session_id, c.created_at, c.updated_at,
       v.external_id AS visitor_external_id, v.display_name AS visitor_display_name
FROM conversations c
JOIN visitors v ON v.id = c.visitor_id
WHERE c.workspace_id = $1
  AND v.external_id <> 'eval-harness-runner'
  AND ($2::text = '' OR c.status = $2)
ORDER BY c.updated_at DESC
LIMIT $3;

-- name: UpdateConversationStatus :one
UPDATE conversations
SET status = $3,
    assigned_operator_id = $4,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, visitor_id, status, assigned_operator_id, verified_state, session_state, created_at, updated_at, channel_kind, skill_group_slug, snoozed_until, tags, context_cleared_at, embed_channel_id, active_adk_session_id;

-- name: UpdateConversationState :exec
UPDATE conversations
SET verified_state = $3,
    session_state = $4,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2;

-- name: CreateMessage :one
INSERT INTO messages (conversation_id, workspace_id, role, sender_id, content, metadata)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, conversation_id, workspace_id, role, sender_id, content, metadata, created_at;

-- name: ListMessagesByConversation :many
SELECT id, conversation_id, workspace_id, role, sender_id, content, metadata, created_at
FROM messages
WHERE conversation_id = $1 AND workspace_id = $2
ORDER BY created_at ASC;
