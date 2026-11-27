-- name: CreateHandoffPackage :one
INSERT INTO handoff_packages (workspace_id, conversation_id, reason, intent, verified_entities, actions_taken, suggested_next_step, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'open')
RETURNING id, workspace_id, conversation_id, reason, intent, verified_entities, actions_taken, suggested_next_step, status, claimed_by, created_at, updated_at;

-- name: GetLatestHandoffPackageByConversation :one
SELECT id, workspace_id, conversation_id, reason, intent, verified_entities, actions_taken, suggested_next_step, status, claimed_by, created_at, updated_at
FROM handoff_packages
WHERE workspace_id = $1 AND conversation_id = $2
ORDER BY created_at DESC
LIMIT 1;

-- name: ListHandoffPackagesByWorkspace :many
SELECT id, workspace_id, conversation_id, reason, intent, verified_entities, actions_taken, suggested_next_step, status, claimed_by, created_at, updated_at
FROM handoff_packages
WHERE workspace_id = $1
  AND ($2::text = '' OR status = $2)
ORDER BY created_at DESC
LIMIT $3;

-- name: UpdateHandoffPackageStatus :exec
UPDATE handoff_packages
SET status = $3,
    claimed_by = COALESCE($4, claimed_by),
    updated_at = NOW()
WHERE workspace_id = $1 AND conversation_id = $2 AND status IN ('open', 'claimed');
