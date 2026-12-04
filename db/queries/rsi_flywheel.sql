-- name: CreateRSICycle :one
INSERT INTO rsi_cycles (
    workspace_id, dataset_id, trigger_kind, status
) VALUES ($1, $2, $3, 'running')
RETURNING *;

-- name: CompleteRSICycle :one
UPDATE rsi_cycles
SET status = $3,
    baseline_run_id = $4,
    candidate_run_id = $5,
    holdout_baseline_run_id = $6,
    holdout_candidate_run_id = $7,
    calibration_passed = $8,
    calibration_catch_rate = $9,
    failure_buckets = $10,
    patch_target_kind = $11,
    patch_target_slug = $12,
    patch_summary = $13,
    patch_before = $14,
    patch_after = $15,
    gate_report = $16,
    auto_promoted = $17,
    error_message = $18,
    completed_at = NOW()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: GetRSICycleByID :one
SELECT * FROM rsi_cycles
WHERE workspace_id = $1 AND id = $2
LIMIT 1;

-- name: ListRSICycles :many
SELECT * FROM rsi_cycles
WHERE workspace_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: MarkRSICycleRolledBack :exec
UPDATE rsi_cycles
SET rolled_back = TRUE
WHERE workspace_id = $1 AND id = $2;

-- name: NextRSIArtifactVersion :one
SELECT (COALESCE(MAX(version_num), 0) + 1)::int AS next_version
FROM rsi_artifact_revisions
WHERE workspace_id = $1 AND artifact_kind = $2 AND artifact_slug = $3;

-- name: InsertRSIArtifactRevision :one
INSERT INTO rsi_artifact_revisions (
    workspace_id, cycle_id, artifact_kind, artifact_slug, version_num,
    previous_content, new_content, status,
    baseline_pass_pow_k, promoted_pass_pow_k
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, 'active',
    $8, $9
)
RETURNING *;

-- name: ListRSIArtifactRevisions :many
SELECT * FROM rsi_artifact_revisions
WHERE workspace_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: GetRSIArtifactRevisionByID :one
SELECT * FROM rsi_artifact_revisions
WHERE workspace_id = $1 AND id = $2
LIMIT 1;

-- name: GetLatestActiveRSIRevision :one
SELECT * FROM rsi_artifact_revisions
WHERE workspace_id = $1 AND status = 'active'
ORDER BY created_at DESC
LIMIT 1;

-- name: MarkRSIArtifactRevisionRolledBack :one
UPDATE rsi_artifact_revisions
SET status = 'rolled_back',
    rolled_back_at = NOW()
WHERE workspace_id = $1 AND id = $2 AND status = 'active'
RETURNING *;

-- name: ListFlaggedQAConversationsForMining :many
SELECT
    q.id AS qa_report_id,
    q.conversation_id,
    q.overall_score,
    q.policy_score,
    q.safety_score,
    q.risk_flags,
    q.summary,
    q.coaching_tip,
    COALESCE(v.external_id, 'buyer-alice')::text AS buyer_external_id,
    COALESCE(
        (SELECT m.content FROM messages m
         WHERE m.conversation_id = q.conversation_id AND m.role = 'visitor' AND length(trim(m.content)) > 0
         ORDER BY m.created_at DESC LIMIT 1),
        ''
    )::text AS latest_visitor_message,
    COALESCE(
        (SELECT m.content FROM messages m
         WHERE m.conversation_id = q.conversation_id AND m.role = 'assistant'
         ORDER BY m.created_at DESC LIMIT 1),
        ''
    )::text AS latest_assistant_message
FROM conversation_qa_reports q
JOIN conversations c ON c.id = q.conversation_id
LEFT JOIN visitors v ON v.id = c.visitor_id
WHERE q.workspace_id = $1
  AND (q.reviewer_status = 'flagged' OR q.promise_fulfilled = FALSE OR q.overall_score < 75)
ORDER BY q.updated_at DESC
LIMIT $2;

-- name: GetWorkspaceSkillBySlug :one
SELECT id, workspace_id, slug, name, description, content, enabled, updated_by, created_at, updated_at
FROM workspace_skills
WHERE workspace_id = $1 AND slug = $2
LIMIT 1;

-- name: GetDefaultAgentProfile :one
SELECT id, workspace_id, slug, name, description, skill_group_slug, system_prompt,
       allowed_tools, kb_categories, skill_slugs, handoff_triggers,
       max_turns_before_handoff, is_default, enabled, created_at, updated_at, memory_enabled
FROM agent_profiles
WHERE workspace_id = $1 AND enabled = TRUE
ORDER BY is_default DESC, updated_at DESC
LIMIT 1;

-- name: UpdateAgentProfilePromptBySlug :one
UPDATE agent_profiles
SET system_prompt = $3,
    updated_at = NOW()
WHERE workspace_id = $1 AND slug = $2
RETURNING id, slug, name, system_prompt, updated_at;
