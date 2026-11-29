-- name: ListCannedResponses :many
SELECT id, workspace_id, short_code, title, content, category, created_at, updated_at
FROM canned_responses
WHERE workspace_id = $1
ORDER BY short_code ASC
LIMIT 100;

-- name: UpsertCannedResponse :one
INSERT INTO canned_responses (workspace_id, short_code, title, content, category)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, short_code)
DO UPDATE SET
    title = EXCLUDED.title,
    content = EXCLUDED.content,
    category = EXCLUDED.category,
    updated_at = NOW()
RETURNING id, workspace_id, short_code, title, content, category, created_at, updated_at;

-- name: DeleteCannedResponse :execrows
DELETE FROM canned_responses
WHERE id = $1 AND workspace_id = $2;
