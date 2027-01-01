-- name: UpsertPromptExperiment :one
INSERT INTO prompt_experiments (
    id, workspace_id, objective, status, verdict, verdict_reason,
    baseline_prompt, candidate_prompt, baseline_metrics, candidate_metrics,
    approval, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10,
    $11, $12, $13
)
ON CONFLICT (id) DO UPDATE
SET workspace_id = EXCLUDED.workspace_id,
    objective = EXCLUDED.objective,
    status = EXCLUDED.status,
    verdict = EXCLUDED.verdict,
    verdict_reason = EXCLUDED.verdict_reason,
    baseline_prompt = EXCLUDED.baseline_prompt,
    candidate_prompt = EXCLUDED.candidate_prompt,
    baseline_metrics = EXCLUDED.baseline_metrics,
    candidate_metrics = EXCLUDED.candidate_metrics,
    approval = EXCLUDED.approval,
    updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: ListPromptExperiments :many
SELECT *
FROM prompt_experiments
WHERE workspace_id = $1
ORDER BY updated_at DESC, id ASC;

-- name: ListAllPromptExperiments :many
SELECT *
FROM prompt_experiments
ORDER BY updated_at DESC, id ASC;

-- name: GetPromptExperiment :one
SELECT *
FROM prompt_experiments
WHERE id = $1 AND workspace_id = $2;
