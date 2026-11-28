-- name: PingDB :one
SELECT 1::int AS ok;

-- name: GetWorkspaceBySlug :one
SELECT id, slug, name, created_at, updated_at, is_sandbox, expires_at
FROM workspaces
WHERE slug = $1;

-- name: UpsertWorkspace :one
INSERT INTO workspaces (slug, name)
VALUES ($1, $2)
ON CONFLICT (slug) DO UPDATE SET name = EXCLUDED.name, updated_at = NOW()
RETURNING id, slug, name, created_at, updated_at, is_sandbox, expires_at;
