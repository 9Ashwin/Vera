-- Embed Channels & Origin Policy Queries

-- name: CreateEmbedChannel :one
INSERT INTO embed_channels (
    workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
    publish_token, allowed_origins, welcome_message, primary_color, page_title,
    widget_position, rate_limit_per_minute, rate_limit_per_day,
    allow_file_upload, default_locale, webhook_url, webhook_secret
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13,
    $14, $15, $16, $17
)
RETURNING id, workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
          publish_token, allowed_origins, welcome_message, primary_color, page_title,
          widget_position, rate_limit_per_minute, rate_limit_per_day,
          allow_file_upload, default_locale, webhook_url, (webhook_secret <> '')::boolean AS has_webhook_secret,
          created_at, updated_at;

-- name: ListEmbedChannelsByWorkspace :many
SELECT id, workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
       publish_token, allowed_origins, welcome_message, primary_color, page_title,
       widget_position, rate_limit_per_minute, rate_limit_per_day,
       allow_file_upload, default_locale, webhook_url, (webhook_secret <> '')::boolean AS has_webhook_secret,
       created_at, updated_at
FROM embed_channels
WHERE workspace_id = $1
ORDER BY created_at DESC;

-- name: GetEmbedChannelByID :one
SELECT id, workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
       publish_token, allowed_origins, welcome_message, primary_color, page_title,
       widget_position, rate_limit_per_minute, rate_limit_per_day,
       allow_file_upload, default_locale, webhook_url, webhook_secret,
       created_at, updated_at
FROM embed_channels
WHERE id = $1;

-- name: GetEmbedChannelByWorkspaceAndID :one
SELECT id, workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
       publish_token, allowed_origins, welcome_message, primary_color, page_title,
       widget_position, rate_limit_per_minute, rate_limit_per_day,
       allow_file_upload, default_locale, webhook_url, (webhook_secret <> '')::boolean AS has_webhook_secret,
       created_at, updated_at
FROM embed_channels
WHERE id = $1 AND workspace_id = $2;

-- name: UpdateEmbedChannel :one
UPDATE embed_channels
SET name = $3,
    enabled = $4,
    agent_profile_id = $5,
    default_skill_group_slug = $6,
    allowed_origins = $7,
    welcome_message = $8,
    primary_color = $9,
    page_title = $10,
    widget_position = $11,
    rate_limit_per_minute = $12,
    rate_limit_per_day = $13,
    allow_file_upload = $14,
    default_locale = $15,
    webhook_url = $16,
    webhook_secret = CASE WHEN sqlc.arg(webhook_secret)::text <> '' THEN sqlc.arg(webhook_secret)::text ELSE webhook_secret END,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, name, enabled, agent_profile_id, default_skill_group_slug,
          publish_token, allowed_origins, welcome_message, primary_color, page_title,
          widget_position, rate_limit_per_minute, rate_limit_per_day,
          allow_file_upload, default_locale, webhook_url, (webhook_secret <> '')::boolean AS has_webhook_secret,
          created_at, updated_at;

-- name: RotateEmbedChannelToken :one
UPDATE embed_channels
SET publish_token = $3,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, publish_token, updated_at;

-- name: DeleteEmbedChannel :execrows
DELETE FROM embed_channels
WHERE id = $1 AND workspace_id = $2;

-- name: CountEmbedChannelConversations :one
SELECT COUNT(*)::bigint
FROM conversations
WHERE embed_channel_id = $1;

-- name: SetConversationEmbedChannel :exec
UPDATE conversations
SET embed_channel_id = $2,
    skill_group_slug = $3,
    channel_kind = 'web_widget',
    updated_at = NOW()
WHERE id = $1;
