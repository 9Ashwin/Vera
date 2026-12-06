-- Context Clearance Barrier & Visitor Insights / Activity Queries

-- name: SetConversationContextClearedAt :one
UPDATE conversations
SET context_cleared_at = NOW(),
    active_adk_session_id = gen_random_uuid()::text,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, context_cleared_at, active_adk_session_id;

-- name: UpsertVisitorInsight :one
INSERT INTO visitor_insights (workspace_id, visitor_id, emotion_score, satisfaction_estimate, intent, summary, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (workspace_id, visitor_id)
DO UPDATE SET
    emotion_score = EXCLUDED.emotion_score,
    satisfaction_estimate = EXCLUDED.satisfaction_estimate,
    intent = EXCLUDED.intent,
    summary = EXCLUDED.summary,
    updated_at = NOW()
RETURNING workspace_id, visitor_id, emotion_score, satisfaction_estimate, intent, summary, updated_at;

-- name: GetVisitorInsight :one
SELECT workspace_id, visitor_id, emotion_score, satisfaction_estimate, intent, summary, updated_at
FROM visitor_insights
WHERE workspace_id = $1 AND visitor_id = $2;

-- name: CreateVisitorActivity :one
INSERT INTO visitor_activities (workspace_id, visitor_id, event_type, title, page_url, metadata)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, visitor_id, event_type, title, page_url, metadata, created_at;

-- name: ListVisitorActivities :many
SELECT id, workspace_id, visitor_id, event_type, title, page_url, metadata, created_at
FROM visitor_activities
WHERE workspace_id = $1 AND visitor_id = $2
ORDER BY created_at DESC
LIMIT $3;
