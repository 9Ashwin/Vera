-- ACD Smart Queue & Least-Loaded Operator Auto-Assignment Queries

-- name: ListACDOnlineOperatorLoads :many
SELECT
    o.id,
    o.name,
    o.status,
    o.is_active,
    o.max_concurrent_chats,
    o.skill_groups,
    o.wecom_userid,
    o.feishu_open_id,
    COUNT(c.id)::int AS active_chat_count
FROM operator_workspaces ow
JOIN operators o ON o.id = ow.operator_id
LEFT JOIN conversations c
    ON c.workspace_id = ow.workspace_id
   AND c.assigned_operator_id = o.id
   AND c.status = 'human_handling'
WHERE ow.workspace_id = $1
  AND o.is_active = TRUE
  AND o.status = 'online'
  AND ow.role IN ('owner', 'admin', 'operator')
GROUP BY o.id, o.name, o.status, o.is_active, o.max_concurrent_chats, o.skill_groups, o.wecom_userid, o.feishu_open_id
ORDER BY active_chat_count ASC, o.id ASC;

-- name: ListWaitingHumanConversations :many
SELECT id, workspace_id, visitor_id, skill_group_slug, updated_at
FROM conversations
WHERE workspace_id = $1
  AND status = 'human_handling'
  AND assigned_operator_id IS NULL
ORDER BY updated_at ASC
LIMIT $2;

-- name: ClaimUnassignedConversationACD :execrows
UPDATE conversations
SET assigned_operator_id = $3,
    updated_at = NOW()
WHERE id = $1
  AND workspace_id = $2
  AND status = 'human_handling'
  AND assigned_operator_id IS NULL;

-- name: UpdateOperatorCapacity :one
UPDATE operators
SET max_concurrent_chats = $2,
    skill_groups = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, email, name, role, avatar_url, status, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id;

-- name: UpdateOperatorIMAccounts :one
UPDATE operators
SET wecom_userid = $2,
    feishu_open_id = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, email, name, role, avatar_url, status, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id;
