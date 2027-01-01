-- name: CreateSupportJob :one
INSERT INTO support_jobs (
    id, workspace_id, conversation_id, kind, title, status, payload,
    check_interval_seconds, deadline, revision, plan_version, replan_count,
    last_replan_reason, last_scan_at, next_scan_at, last_error, result_summary,
    logs, created_at, updated_at, steps
) VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    $8, $9, $10, $11, $12,
    $13, $14, $15, $16, $17,
    $18, $19, $20, $21
)
RETURNING *;

-- name: GetSupportJob :one
SELECT * FROM support_jobs WHERE id = $1;

-- name: ListSupportJobsByWorkspace :many
SELECT * FROM support_jobs
WHERE workspace_id = $1
ORDER BY updated_at DESC;

-- name: ListAllSupportJobs :many
SELECT * FROM support_jobs
ORDER BY updated_at DESC;

-- name: UpdateSupportJob :one
UPDATE support_jobs SET
    workspace_id = $2,
    conversation_id = $3,
    kind = $4,
    title = $5,
    status = $6,
    payload = $7,
    check_interval_seconds = $8,
    deadline = $9,
    revision = $10,
    plan_version = $11,
    replan_count = $12,
    last_replan_reason = $13,
    last_scan_at = $14,
    next_scan_at = $15,
    last_error = $16,
    result_summary = $17,
    logs = $18,
    updated_at = $19,
    steps = $21
WHERE id = $1 AND revision = $20
RETURNING *;
