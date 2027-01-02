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

-- name: GetPromptABAssignment :one
SELECT *
FROM prompt_ab_assignments
WHERE experiment_id = $1 AND conversation_id = $2 AND workspace_id = $3;

-- name: UpsertPromptABAssignment :one
INSERT INTO prompt_ab_assignments (experiment_id, conversation_id, workspace_id, variant, visitor_id)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (experiment_id, conversation_id) DO UPDATE
SET variant = prompt_ab_assignments.variant
RETURNING *;

-- name: GetOnlineABVariantAggregates :many
SELECT
    a.variant,
    COUNT(DISTINCT a.conversation_id)::bigint AS conversations_count,
    COUNT(DISTINCT a.conversation_id) FILTER (WHERE c.status = 'human_handling' OR EXISTS (
        SELECT 1 FROM handoff_packages hp WHERE hp.workspace_id = a.workspace_id AND hp.conversation_id = a.conversation_id
    ))::bigint AS handoff_conversations,
    COALESCE(SUM((
        SELECT COUNT(*) FROM messages m
        WHERE m.workspace_id = a.workspace_id AND m.conversation_id = a.conversation_id AND m.role = 'assistant'
    )), 0)::bigint AS assistant_turns,
    COALESCE(SUM((
        SELECT COUNT(*) FROM message_feedback mf
        WHERE mf.workspace_id = a.workspace_id AND mf.conversation_id = a.conversation_id AND mf.rating = 'up'
    )), 0)::bigint AS thumbs_up,
    COALESCE(SUM((
        SELECT COUNT(*) FROM message_feedback mf
        WHERE mf.workspace_id = a.workspace_id AND mf.conversation_id = a.conversation_id AND mf.rating = 'down'
    )), 0)::bigint AS thumbs_down,
    COUNT(DISTINCT CASE WHEN EXISTS (
        SELECT 1 FROM message_feedback mf WHERE mf.workspace_id = a.workspace_id AND mf.conversation_id = a.conversation_id
    ) THEN COALESCE(a.visitor_id, c.visitor_id) END)::bigint AS feedback_visitors,
    COALESCE(AVG(qr.overall_score), 0)::float8 AS avg_qa_score,
    COALESCE(AVG((
        SELECT AVG(ar.latency_ms) FROM agent_runs ar
        WHERE ar.workspace_id = a.workspace_id AND ar.conversation_id = a.conversation_id
    )), 0)::float8 AS avg_latency_ms
FROM prompt_ab_assignments a
JOIN conversations c ON c.id = a.conversation_id AND c.workspace_id = a.workspace_id
LEFT JOIN conversation_qa_reports qr ON qr.workspace_id = a.workspace_id AND qr.conversation_id = a.conversation_id
WHERE a.workspace_id = $1 AND a.experiment_id = $2
GROUP BY a.variant
ORDER BY a.variant ASC;
