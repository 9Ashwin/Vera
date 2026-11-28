-- name: UpsertEvalDataset :one
INSERT INTO eval_datasets (workspace_id, name, version, description)
VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id, name, version) DO UPDATE
SET description = EXCLUDED.description,
    updated_at = NOW()
RETURNING *;

-- name: GetEvalDatasetByID :one
SELECT * FROM eval_datasets
WHERE workspace_id = $1 AND id = $2
LIMIT 1;

-- name: ListEvalDatasets :many
SELECT
    d.*,
    (SELECT COUNT(*)::bigint FROM eval_cases c WHERE c.dataset_id = d.id) AS case_count
FROM eval_datasets d
WHERE d.workspace_id = $1
ORDER BY d.created_at DESC;

-- name: UpsertEvalCase :one
INSERT INTO eval_cases (
    workspace_id, dataset_id, case_key, category, buyer_external_id,
    input_message, reference_answer, expected_tools, forbidden_tools,
    must_contain, must_not_contain, require_citations, is_critical_gate, source_feedback_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT (dataset_id, case_key) DO UPDATE
SET category = EXCLUDED.category,
    buyer_external_id = EXCLUDED.buyer_external_id,
    input_message = EXCLUDED.input_message,
    reference_answer = EXCLUDED.reference_answer,
    expected_tools = EXCLUDED.expected_tools,
    forbidden_tools = EXCLUDED.forbidden_tools,
    must_contain = EXCLUDED.must_contain,
    must_not_contain = EXCLUDED.must_not_contain,
    require_citations = EXCLUDED.require_citations,
    is_critical_gate = EXCLUDED.is_critical_gate
RETURNING *;

-- name: ListEvalCasesByDataset :many
SELECT * FROM eval_cases
WHERE workspace_id = $1 AND dataset_id = $2
ORDER BY created_at ASC;

-- name: DeleteEvalCase :exec
DELETE FROM eval_cases
WHERE workspace_id = $1 AND id = $2;

-- name: CreateEvalRun :one
INSERT INTO eval_runs (
    workspace_id, dataset_id, candidate_name, model_slot, model_name,
    prompt_override, judge_enabled, status, total_cases, created_by
) VALUES ($1, $2, $3, $4, $5, $6, $7, 'running', $8, $9)
RETURNING *;

-- name: CompleteEvalRun :one
UPDATE eval_runs
SET status = $3,
    completed_cases = $4,
    passed_cases = $5,
    critical_failures = $6,
    avg_score = $7,
    avg_latency_ms = $8,
    total_tokens = $9,
    decision = $10,
    completed_at = NOW()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: GetEvalRunByID :one
SELECT * FROM eval_runs
WHERE workspace_id = $1 AND id = $2
LIMIT 1;

-- name: ListEvalRuns :many
SELECT * FROM eval_runs
WHERE workspace_id = $1
  AND ($2::uuid IS NULL OR dataset_id = $2)
ORDER BY created_at DESC
LIMIT $3;

-- name: InsertEvalCaseResult :one
INSERT INTO eval_case_results (
    workspace_id, run_id, case_id, case_key, category, input_message,
    actual_response, tools_called, citations, score, passed,
    critical_failure, failure_reasons, rubric_scores, judge_reason,
    latency_ms, total_tokens
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING *;

-- name: ListEvalCaseResultsByRun :many
SELECT * FROM eval_case_results
WHERE workspace_id = $1 AND run_id = $2
ORDER BY created_at ASC;

-- name: GetFeedbackWithMessageByID :one
SELECT
    f.id,
    f.workspace_id,
    f.conversation_id,
    f.message_id,
    f.visitor_id,
    f.rating,
    f.reason,
    f.status,
    m.content AS assistant_content,
    v.external_id AS visitor_external_id
FROM message_feedback f
JOIN messages m ON m.id = f.message_id
JOIN visitors v ON v.id = f.visitor_id
WHERE f.workspace_id = $1 AND f.id = $2
LIMIT 1;
