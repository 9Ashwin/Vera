-- IM Channel Sessions (User / Thread Scoping), Long-Connection Startup, and Conversation IM Routing Context

-- name: GetActiveIMChannelSession :one
SELECT id, workspace_id, channel_id, platform, external_user_id, chat_id, thread_id, conversation_id, is_active, created_at, updated_at
FROM im_channel_sessions
WHERE channel_id = $1
  AND external_user_id = $2
  AND chat_id = $3
  AND thread_id = $4
  AND is_active = TRUE;

-- name: DeactivateIMChannelSession :execrows
UPDATE im_channel_sessions
SET is_active = FALSE, updated_at = NOW()
WHERE channel_id = $1
  AND external_user_id = $2
  AND chat_id = $3
  AND thread_id = $4
  AND is_active = TRUE;

-- name: DeactivateIMChannelSessionByConv :execrows
UPDATE im_channel_sessions
SET is_active = FALSE, updated_at = NOW()
WHERE conversation_id = $1
  AND is_active = TRUE;

-- name: CreateIMChannelSession :one
INSERT INTO im_channel_sessions (
    workspace_id, channel_id, platform, external_user_id, chat_id, thread_id, conversation_id, is_active
) VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE)
RETURNING id, workspace_id, channel_id, platform, external_user_id, chat_id, thread_id, conversation_id, is_active, created_at, updated_at;

-- name: TouchIMChannelSession :exec
UPDATE im_channel_sessions
SET updated_at = NOW()
WHERE id = $1;

-- name: ListActiveChannelsByKinds :many
SELECT id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at
FROM channels
WHERE status = 'active'
  AND kind = ANY(sqlc.arg(kinds)::text[])
ORDER BY created_at ASC;

-- name: ListActiveChannelsByWorkspaceAndKinds :many
SELECT id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at
FROM channels
WHERE workspace_id = $1
  AND status = 'active'
  AND kind = ANY(sqlc.arg(kinds)::text[])
ORDER BY created_at ASC;

-- name: GetConversationIMContext :one
SELECT
    c.id AS conversation_id,
    c.workspace_id,
    c.channel_kind,
    COALESCE(c.skill_group_slug, 'general')::text AS skill_group_slug,
    COALESCE(v.external_id, '')::text AS visitor_external_id,
    COALESCE(v.display_name, '')::text AS visitor_display_name,
    COALESCE(im.external_user_id, v.external_id, '')::text AS im_external_user_id,
    COALESCE(im.chat_id, '')::text AS im_chat_id,
    COALESCE(im.thread_id, '')::text AS im_thread_id,
    ch.id AS channel_id,
    COALESCE(ch.kind, '')::text AS source_channel_kind,
    COALESCE(ch.config, '{}'::jsonb) AS source_channel_config
FROM conversations c
LEFT JOIN visitors v ON v.id = c.visitor_id
LEFT JOIN im_channel_sessions im
    ON im.conversation_id = c.id
   AND im.is_active = TRUE
LEFT JOIN channels ch ON ch.id = im.channel_id
WHERE c.id = $1 AND c.workspace_id = $2
ORDER BY im.updated_at DESC NULLS LAST
LIMIT 1;
