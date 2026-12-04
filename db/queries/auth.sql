-- name: GetOperatorByEmail :one
SELECT id, workspace_id, email, name, role, password_hash, is_active, created_at, updated_at, avatar_url, status, token_version, must_change_password, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id
FROM operators
WHERE workspace_id = $1 AND LOWER(email) = LOWER(sqlc.arg(email)::text);

-- name: GetOperatorByID :one
SELECT id, workspace_id, email, name, role, password_hash, is_active, created_at, updated_at, avatar_url, status, token_version, must_change_password, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id
FROM operators
WHERE id = $1;

-- name: UpsertOperator :one
INSERT INTO operators (workspace_id, email, name, role, password_hash)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, email) DO UPDATE
SET name = EXCLUDED.name, role = EXCLUDED.role, updated_at = NOW()
RETURNING id, workspace_id, email, name, role, password_hash, is_active, created_at, updated_at, avatar_url, status, token_version, must_change_password, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id;

-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (operator_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, operator_id, token_hash, expires_at, revoked_at, created_at;

-- name: GetRefreshTokenByHash :one
SELECT id, operator_id, token_hash, expires_at, revoked_at, created_at
FROM refresh_tokens
WHERE token_hash = $1;

-- name: RevokeRefreshTokenByHash :exec
UPDATE refresh_tokens
SET revoked_at = NOW()
WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: CreateAPIKey :one
INSERT INTO api_keys (workspace_id, name, key_prefix, key_hash, scopes, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, name, key_prefix, key_hash, scopes, created_by, revoked_at, last_used_at, created_at;

-- name: ListAPIKeysByWorkspace :many
SELECT id, workspace_id, name, key_prefix, scopes, created_by, revoked_at, last_used_at, created_at
FROM api_keys
WHERE workspace_id = $1
ORDER BY created_at DESC;

-- name: GetAPIKeyByHash :one
SELECT id, workspace_id, name, key_prefix, key_hash, scopes, created_by, revoked_at, last_used_at, created_at
FROM api_keys
WHERE key_hash = $1;

-- name: RevokeAPIKey :execrows
UPDATE api_keys
SET revoked_at = NOW()
WHERE id = $1 AND workspace_id = $2 AND revoked_at IS NULL;

-- name: TouchAPIKeyLastUsed :exec
UPDATE api_keys
SET last_used_at = NOW()
WHERE id = $1;

-- name: UpsertVisitor :one
INSERT INTO visitors (workspace_id, external_id, display_name, metadata)
VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id, external_id) DO UPDATE
SET display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE visitors.display_name END,
    updated_at = NOW()
RETURNING id, workspace_id, external_id, display_name, metadata, created_at, updated_at;

-- name: GetVisitorByID :one
SELECT id, workspace_id, external_id, display_name, metadata, created_at, updated_at
FROM visitors
WHERE id = $1 AND workspace_id = $2;

-- name: ListVisitorsByWorkspace :many
SELECT id, workspace_id, external_id, display_name, metadata, created_at, updated_at
FROM visitors
WHERE workspace_id = $1
ORDER BY created_at ASC;

-- name: CreateAuditLog :one
INSERT INTO audit_logs (workspace_id, actor_type, actor_id, action, resource_type, resource_id, payload, trace_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, workspace_id, actor_type, actor_id, action, resource_type, resource_id, payload, trace_id, created_at;

-- name: ListAuditLogsByWorkspace :many
SELECT id, workspace_id, actor_type, actor_id, action, resource_type, resource_id, payload, trace_id, created_at
FROM audit_logs
WHERE workspace_id = $1
ORDER BY created_at DESC
LIMIT $2;
