-- Enterprise member management, workspace invitations, token revocation, and sandbox governance.

-- name: FindOperatorByEmailAnyWorkspace :one
SELECT id, workspace_id, email, name, role, password_hash, is_active, created_at, updated_at, avatar_url, status, token_version, must_change_password, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id
FROM operators
WHERE LOWER(email) = LOWER($1)
ORDER BY created_at ASC
LIMIT 1;

-- name: GetOperatorSecurityState :one
SELECT id, is_active, token_version
FROM operators
WHERE id = $1;

-- name: CreateOperatorAccount :one
INSERT INTO operators (workspace_id, email, name, role, password_hash, must_change_password)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, email, name, role, password_hash, is_active, created_at, updated_at, avatar_url, status, token_version, must_change_password, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id;

-- name: ListWorkspaceMembers :many
SELECT
    o.id,
    o.email,
    o.name,
    o.avatar_url,
    o.status,
    o.is_active,
    o.must_change_password,
    ow.role,
    ow.created_at AS joined_at,
    o.created_at
FROM operator_workspaces ow
JOIN operators o ON o.id = ow.operator_id
WHERE ow.workspace_id = $1
ORDER BY
    CASE ow.role
        WHEN 'owner' THEN 1
        WHEN 'admin' THEN 2
        WHEN 'operator' THEN 3
        ELSE 4
    END,
    ow.created_at ASC;

-- name: GetWorkspaceMember :one
SELECT
    o.id,
    o.workspace_id AS home_workspace_id,
    o.email,
    o.name,
    o.avatar_url,
    o.status,
    o.is_active,
    o.must_change_password,
    ow.role,
    ow.created_at AS joined_at
FROM operator_workspaces ow
JOIN operators o ON o.id = ow.operator_id
WHERE ow.workspace_id = $1 AND ow.operator_id = $2;

-- name: CountWorkspaceOwners :one
SELECT COUNT(*)::int AS count
FROM operator_workspaces ow
JOIN operators o ON o.id = ow.operator_id
WHERE ow.workspace_id = $1 AND ow.role = 'owner' AND o.is_active = TRUE;

-- name: UpdateWorkspaceMemberRole :exec
UPDATE operator_workspaces
SET role = $3
WHERE workspace_id = $1 AND operator_id = $2;

-- name: SyncOperatorHomeRole :exec
UPDATE operators
SET role = $3, updated_at = NOW()
WHERE id = $1 AND workspace_id = $2;

-- name: SetOperatorActiveStatus :one
UPDATE operators
SET is_active = $2,
    token_version = token_version + 1,
    updated_at = NOW()
WHERE id = $1
RETURNING id, is_active, token_version;

-- name: UpdateOperatorPassword :one
UPDATE operators
SET password_hash = $2,
    must_change_password = $3,
    token_version = token_version + 1,
    updated_at = NOW()
WHERE id = $1
RETURNING id, token_version, must_change_password;

-- name: RemoveOperatorFromWorkspace :execrows
DELETE FROM operator_workspaces
WHERE workspace_id = $1 AND operator_id = $2;

-- name: RevokeAllRefreshTokensForOperator :exec
UPDATE refresh_tokens
SET revoked_at = NOW()
WHERE operator_id = $1 AND revoked_at IS NULL;

-- name: CreateWorkspaceInvitation :one
INSERT INTO workspace_invitations (workspace_id, token_hash, role, note, max_uses, created_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, workspace_id, token_hash, role, note, max_uses, used_count, created_by, expires_at, revoked_at, created_at;

-- name: ListWorkspaceInvitations :many
SELECT
    wi.id,
    wi.workspace_id,
    wi.role,
    wi.note,
    wi.max_uses,
    wi.used_count,
    wi.created_by,
    COALESCE(o.name, '') AS created_by_name,
    wi.expires_at,
    wi.revoked_at,
    wi.created_at
FROM workspace_invitations wi
LEFT JOIN operators o ON o.id = wi.created_by
WHERE wi.workspace_id = $1
ORDER BY wi.created_at DESC
LIMIT 50;

-- name: GetWorkspaceInvitationByHash :one
SELECT
    wi.id,
    wi.workspace_id,
    w.slug AS workspace_slug,
    w.name AS workspace_name,
    wi.role,
    wi.note,
    wi.max_uses,
    wi.used_count,
    wi.expires_at,
    wi.revoked_at,
    wi.created_at
FROM workspace_invitations wi
JOIN workspaces w ON w.id = wi.workspace_id
WHERE wi.token_hash = $1;

-- name: IncrementInvitationUsage :execrows
UPDATE workspace_invitations
SET used_count = used_count + 1
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > NOW()
  AND (max_uses = 0 OR used_count < max_uses);

-- name: RevokeWorkspaceInvitation :execrows
UPDATE workspace_invitations
SET revoked_at = NOW()
WHERE id = $1 AND workspace_id = $2 AND revoked_at IS NULL;

-- name: CreateSandboxWorkspace :one
INSERT INTO workspaces (slug, name, is_sandbox, expires_at)
VALUES ($1, $2, TRUE, $3)
RETURNING id, slug, name, is_sandbox, expires_at, created_at, updated_at;

-- name: CountActiveSandboxes :one
SELECT COUNT(*)::int AS count
FROM workspaces
WHERE is_sandbox = TRUE AND (expires_at IS NULL OR expires_at > NOW());

-- name: DeleteExpiredSandboxes :execrows
DELETE FROM workspaces
WHERE is_sandbox = TRUE AND expires_at IS NOT NULL AND expires_at <= NOW();

-- name: GetWorkspaceGovernance :one
SELECT id, slug, name, is_sandbox, expires_at
FROM workspaces
WHERE id = $1;

-- name: CountAgentRunsByWorkspace :one
SELECT COUNT(*)::int AS count
FROM agent_runs
WHERE workspace_id = $1;

-- name: FindWorkspaceMemberByFeishuOpenID :one
SELECT
    o.id,
    o.email,
    o.name,
    o.is_active,
    ow.role,
    o.feishu_open_id
FROM operator_workspaces ow
JOIN operators o ON o.id = ow.operator_id
WHERE ow.workspace_id = $1 AND o.feishu_open_id = $2
ORDER BY
    o.is_active ASC,
    CASE ow.role
        WHEN 'viewer' THEN 1
        WHEN 'operator' THEN 2
        WHEN 'admin' THEN 3
        WHEN 'owner' THEN 4
        ELSE 0
    END ASC,
    ow.created_at ASC
LIMIT 1;
