-- name: ClaimToolExecution :one
INSERT INTO tool_executions (workspace_id, conversation_id, tool_call_id, idempotency_key, tool_name, arguments, status)
VALUES ($1, $2, $3, $4, $5, $6, 'pending')
ON CONFLICT (workspace_id, idempotency_key) DO NOTHING
RETURNING id, workspace_id, conversation_id, tool_call_id, idempotency_key, tool_name, arguments, status, result, error_message, created_at, updated_at;

-- name: GetToolExecutionByIdempotencyKey :one
SELECT id, workspace_id, conversation_id, tool_call_id, idempotency_key, tool_name, arguments, status, result, error_message, created_at, updated_at
FROM tool_executions
WHERE workspace_id = $1 AND idempotency_key = $2;

-- name: UpdateToolExecution :one
UPDATE tool_executions
SET status = $2,
    result = $3,
    error_message = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, conversation_id, tool_call_id, idempotency_key, tool_name, arguments, status, result, error_message, created_at, updated_at;

-- name: ListToolExecutionsByConversation :many
SELECT id, workspace_id, conversation_id, tool_call_id, idempotency_key, tool_name, arguments, status, result, error_message, created_at, updated_at
FROM tool_executions
WHERE workspace_id = $1 AND conversation_id = $2
ORDER BY created_at ASC;

-- name: CreateApproval :one
INSERT INTO approvals (workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, expires_at)
VALUES ($1, $2, $3, 'pending', $4, $5, $6, $7, $8, $9)
RETURNING id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at;

-- name: GetApprovalByID :one
SELECT id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at
FROM approvals
WHERE id = $1 AND workspace_id = $2;

-- name: ListApprovalsByWorkspace :many
SELECT id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at
FROM approvals
WHERE workspace_id = $1
  AND ($2::text = '' OR status = $2)
ORDER BY created_at DESC
LIMIT $3;

-- name: ListApprovalsByConversation :many
SELECT id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at
FROM approvals
WHERE workspace_id = $1 AND conversation_id = $2
ORDER BY created_at DESC;

-- name: DecideApproval :one
UPDATE approvals
SET status = $3,
    decided_by_type = $4,
    decided_by_id = $5,
    decision_note = $6,
    decided_at = NOW(),
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2 AND status = 'pending'
RETURNING id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at;

-- name: UpdateApprovalExecution :one
UPDATE approvals
SET execution_status = $3,
    execution_error = $4,
    execution_attempts = execution_attempts + 1,
    executed_at = NOW(),
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, arguments, summary, continuation_state, decided_by_type, decided_by_id, decision_note, decided_at, created_at, updated_at, expires_at, execution_status, execution_error, execution_attempts, executed_at;

-- name: ExpireOverdueApprovals :many
UPDATE approvals
SET status = 'expired',
    decision_note = 'approval_timeout_expired',
    decided_by_type = 'system',
    decided_at = NOW(),
    updated_at = NOW()
WHERE status = 'pending'
  AND expires_at IS NOT NULL
  AND expires_at <= NOW()
RETURNING id, workspace_id, conversation_id, kind, status, tool_call_id, tool_name, summary;

-- name: ResetFailedToolExecution :execrows
DELETE FROM tool_executions
WHERE workspace_id = $1
  AND idempotency_key = $2
  AND status = 'failed';
