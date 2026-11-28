-- name: InsertAgentRun :one
INSERT INTO agent_runs (
    workspace_id, conversation_id, model_slot, model_name,
    prompt_tokens, completion_tokens, latency_ms, ttft_ms, tool_calls, outcome, trace_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, workspace_id, conversation_id, model_slot, model_name, prompt_tokens, completion_tokens, latency_ms, ttft_ms, tool_calls, outcome, trace_id, created_at;

-- name: GetWorkspaceMetricsSummary :one
SELECT
    COUNT(*)::bigint AS total_runs,
    COUNT(*) FILTER (WHERE outcome = 'resolved')::bigint AS resolved_runs,
    COUNT(*) FILTER (WHERE outcome = 'handed_off')::bigint AS handed_off_runs,
    COUNT(*) FILTER (WHERE outcome = 'awaiting_approval')::bigint AS awaiting_approval_runs,
    COUNT(*) FILTER (WHERE outcome = 'failed')::bigint AS failed_runs,
    COALESCE(AVG(latency_ms), 0)::float8 AS avg_latency_ms,
    COALESCE(AVG(ttft_ms) FILTER (WHERE ttft_ms > 0), 0)::float8 AS avg_ttft_ms,
    COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY ttft_ms) FILTER (WHERE ttft_ms > 0), 0)::float8 AS p95_ttft_ms,
    COALESCE(SUM(prompt_tokens), 0)::bigint AS total_prompt_tokens,
    COALESCE(SUM(completion_tokens), 0)::bigint AS total_completion_tokens,
    COALESCE(SUM(tool_calls), 0)::bigint AS total_tool_calls
FROM agent_runs
WHERE workspace_id = $1;

-- name: ListRecentAgentRuns :many
SELECT id, workspace_id, conversation_id, model_slot, model_name, prompt_tokens, completion_tokens, latency_ms, ttft_ms, tool_calls, outcome, trace_id, created_at
FROM agent_runs
WHERE workspace_id = $1
ORDER BY created_at DESC
LIMIT $2;
