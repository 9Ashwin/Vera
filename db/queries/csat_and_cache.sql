-- Persistent CSAT Surveys & Generation-Fenced Read-Only Semantic Cache

-- name: UpsertCSATInvite :one
INSERT INTO csat_surveys (workspace_id, conversation_id, visitor_id, status)
VALUES ($1, $2, $3, 'invited')
ON CONFLICT (workspace_id, conversation_id) DO NOTHING
RETURNING id, workspace_id, conversation_id, visitor_id, status, score, comment, invited_at, submitted_at;

-- name: SubmitCSATSurvey :one
INSERT INTO csat_surveys (workspace_id, conversation_id, visitor_id, status, score, comment, submitted_at)
VALUES ($1, $2, $3, 'submitted', $4, $5, NOW())
ON CONFLICT (workspace_id, conversation_id) DO UPDATE SET
    status = 'submitted',
    score = EXCLUDED.score,
    comment = EXCLUDED.comment,
    submitted_at = NOW()
RETURNING id, workspace_id, conversation_id, visitor_id, status, score, comment, invited_at, submitted_at;

-- name: GetCSATSurveyByConversation :one
SELECT id, workspace_id, conversation_id, visitor_id, status, score, comment, invited_at, submitted_at
FROM csat_surveys
WHERE workspace_id = $1 AND conversation_id = $2;

-- name: GetWorkspaceCSATSummary :one
SELECT
    COUNT(*)::bigint AS total_invited,
    COUNT(*) FILTER (WHERE status = 'submitted')::bigint AS total_submitted,
    COALESCE(AVG(score) FILTER (WHERE status = 'submitted' AND score IS NOT NULL), 0)::float8 AS avg_score,
    COUNT(*) FILTER (WHERE status = 'submitted' AND score = 1)::bigint AS score_1,
    COUNT(*) FILTER (WHERE status = 'submitted' AND score = 2)::bigint AS score_2,
    COUNT(*) FILTER (WHERE status = 'submitted' AND score = 3)::bigint AS score_3,
    COUNT(*) FILTER (WHERE status = 'submitted' AND score = 4)::bigint AS score_4,
    COUNT(*) FILTER (WHERE status = 'submitted' AND score = 5)::bigint AS score_5
FROM csat_surveys
WHERE workspace_id = $1;

-- name: ListRecentCSATSurveys :many
SELECT id, workspace_id, conversation_id, visitor_id, status, score, comment, invited_at, submitted_at
FROM csat_surveys
WHERE workspace_id = $1 AND status = 'submitted'
ORDER BY submitted_at DESC
LIMIT $2;

-- name: GetSemanticCacheByHash :one
SELECT id, query_text, response_text, citations, hit_count, expires_at
FROM semantic_cache_entries
WHERE workspace_id = $1
  AND profile_slug = $2
  AND kb_generation = $3
  AND query_hash = $4
  AND expires_at > NOW();

-- name: SearchSemanticCacheVector :one
SELECT id, query_text, response_text, citations, hit_count, (1 - (embedding <=> $4))::float8 AS sim
FROM semantic_cache_entries
WHERE workspace_id = $1
  AND profile_slug = $2
  AND kb_generation = $3
  AND expires_at > NOW()
  AND embedding IS NOT NULL
ORDER BY embedding <=> $4 ASC
LIMIT 1;

-- name: UpsertSemanticCacheEntry :exec
INSERT INTO semantic_cache_entries (
    workspace_id, profile_slug, kb_generation, query_hash, query_text,
    response_text, citations, embedding, expires_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
ON CONFLICT (workspace_id, profile_slug, kb_generation, query_hash) DO UPDATE SET
    query_text = EXCLUDED.query_text,
    response_text = EXCLUDED.response_text,
    citations = EXCLUDED.citations,
    embedding = EXCLUDED.embedding,
    expires_at = EXCLUDED.expires_at,
    updated_at = NOW();

-- name: TouchSemanticCacheHit :exec
UPDATE semantic_cache_entries
SET hit_count = hit_count + 1,
    updated_at = NOW()
WHERE id = $1;

-- name: DeleteExpiredSemanticCache :execrows
DELETE FROM semantic_cache_entries
WHERE expires_at <= NOW();
