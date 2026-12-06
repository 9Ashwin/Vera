-- Desk Macros, Conversation Snooze & Tags, and Event Automation Rule Queries

-- name: ListDeskMacros :many
SELECT id, workspace_id, slug, name, description, actions, created_at, updated_at
FROM desk_macros
WHERE workspace_id = $1
ORDER BY slug ASC
LIMIT 100;

-- name: GetDeskMacroByID :one
SELECT id, workspace_id, slug, name, description, actions, created_at, updated_at
FROM desk_macros
WHERE id = $1 AND workspace_id = $2;

-- name: UpsertDeskMacro :one
INSERT INTO desk_macros (workspace_id, slug, name, description, actions)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, slug)
DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    actions = EXCLUDED.actions,
    updated_at = NOW()
RETURNING id, workspace_id, slug, name, description, actions, created_at, updated_at;

-- name: DeleteDeskMacro :execrows
DELETE FROM desk_macros
WHERE id = $1 AND workspace_id = $2;

-- name: SetConversationSnooze :one
UPDATE conversations
SET snoozed_until = $3,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, visitor_id, status, assigned_operator_id, verified_state, session_state, created_at, updated_at, channel_kind, skill_group_slug, snoozed_until, tags, context_cleared_at, embed_channel_id, active_adk_session_id;

-- name: WakeDueSnoozedConversations :many
UPDATE conversations
SET snoozed_until = NULL,
    updated_at = NOW()
WHERE snoozed_until IS NOT NULL
  AND snoozed_until <= NOW()
RETURNING id, workspace_id, visitor_id, status, assigned_operator_id, skill_group_slug;

-- name: AddConversationTag :one
UPDATE conversations
SET tags = CASE
        WHEN $3::text = ANY(tags) THEN tags
        ELSE array_append(tags, $3::text)
    END,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, tags;

-- name: ListEnabledEventAutomationRules :many
SELECT id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
       enabled, last_run_at, last_status, last_summary, created_at, updated_at,
       event_trigger, conditions, actions
FROM automation_rules
WHERE workspace_id = $1
  AND enabled = TRUE
  AND trigger_kind = 'event_rule'
  AND event_trigger = $2
ORDER BY created_at ASC;
