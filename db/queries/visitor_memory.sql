-- Governed Visitor Memory v2, Suppressions, Background Extraction Jobs & Compaction Checkpoints

-- name: ListVisitorMemories :many
SELECT id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
       memory_key, tier, expires_at, status, superseded_by, generation
FROM visitor_memories
WHERE workspace_id = $1
  AND visitor_id = $2
  AND status = 'active'
  AND (expires_at IS NULL OR expires_at > NOW())
ORDER BY
    CASE WHEN source = 'operator' THEN 0 ELSE 1 END,
    CASE WHEN tier = 'stable' THEN 0 ELSE 1 END,
    updated_at DESC
LIMIT 100;

-- name: ListVisitorMemoriesByStatus :many
SELECT id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
       memory_key, tier, expires_at, status, superseded_by, generation
FROM visitor_memories
WHERE workspace_id = $1
  AND visitor_id = $2
  AND status = $3::text
  AND ($3::text <> 'active' OR expires_at IS NULL OR expires_at > NOW())
ORDER BY updated_at DESC
LIMIT $4;

-- name: GetVisitorMemoryByID :one
SELECT id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
       memory_key, tier, expires_at, status, superseded_by, generation
FROM visitor_memories
WHERE id = $1 AND workspace_id = $2;

-- name: GetActiveVisitorMemoryByKey :one
SELECT id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
       memory_key, tier, expires_at, status, superseded_by, generation
FROM visitor_memories
WHERE workspace_id = $1
  AND visitor_id = $2
  AND memory_key = $3
  AND status = 'active'
  AND (expires_at IS NULL OR expires_at > NOW())
LIMIT 1;

-- name: CreateVisitorMemory :one
INSERT INTO visitor_memories (
    workspace_id, visitor_id, category, content, source, confidence,
    memory_key, tier, expires_at, status, superseded_by, embedding, generation
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
          memory_key, tier, expires_at, status, superseded_by, generation;

-- name: UpdateVisitorMemoryContent :one
UPDATE visitor_memories
SET category = $3,
    content = $4,
    tier = $5,
    source = $6,
    confidence = $7,
    expires_at = $8,
    embedding = $9,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
          memory_key, tier, expires_at, status, superseded_by, generation;

-- name: PromotePendingVisitorMemory :one
UPDATE visitor_memories
SET status = 'active',
    source = 'operator',
    confidence = 1.0,
    generation = $3,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2 AND status = 'pending'
RETURNING id, workspace_id, visitor_id, category, content, source, confidence, created_at, updated_at,
          memory_key, tier, expires_at, status, superseded_by, generation;

-- name: MarkVisitorMemorySuperseded :exec
UPDATE visitor_memories
SET status = 'superseded',
    superseded_by = $3,
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2;

-- name: MarkVisitorMemoryArchived :execrows
UPDATE visitor_memories
SET status = 'archived',
    updated_at = NOW()
WHERE id = $1 AND workspace_id = $2;

-- name: DeleteVisitorMemory :execrows
DELETE FROM visitor_memories
WHERE id = $1 AND workspace_id = $2;

-- name: DeleteVisitorMemoriesByVisitor :exec
DELETE FROM visitor_memories
WHERE workspace_id = $1 AND visitor_id = $2;

-- name: SearchVisitorMemoriesVector :many
SELECT id, (1 - (embedding <=> $3))::float8 AS sim
FROM visitor_memories
WHERE workspace_id = $1
  AND visitor_id = $2
  AND status = 'active'
  AND (expires_at IS NULL OR expires_at > NOW())
  AND embedding IS NOT NULL
ORDER BY embedding <=> $3 ASC
LIMIT $4;

-- name: GetVisitorMemoryState :one
SELECT workspace_id, visitor_id, enabled, generation, last_extracted_at, cleared_at, updated_at
FROM visitor_memory_states
WHERE workspace_id = $1 AND visitor_id = $2;

-- name: UpsertVisitorMemoryState :one
INSERT INTO visitor_memory_states (workspace_id, visitor_id, enabled, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (workspace_id, visitor_id) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    updated_at = NOW()
RETURNING workspace_id, visitor_id, enabled, generation, last_extracted_at, cleared_at, updated_at;

-- name: TouchVisitorMemoryExtractedAt :exec
INSERT INTO visitor_memory_states (workspace_id, visitor_id, enabled, generation, last_extracted_at, updated_at)
VALUES ($1, $2, TRUE, 1, NOW(), NOW())
ON CONFLICT (workspace_id, visitor_id) DO UPDATE SET
    last_extracted_at = NOW(),
    updated_at = NOW();

-- name: BumpVisitorMemoryGeneration :one
INSERT INTO visitor_memory_states (workspace_id, visitor_id, enabled, generation, cleared_at, updated_at)
VALUES ($1, $2, TRUE, 2, NOW(), NOW())
ON CONFLICT (workspace_id, visitor_id) DO UPDATE SET
    generation = visitor_memory_states.generation + 1,
    cleared_at = NOW(),
    updated_at = NOW()
RETURNING workspace_id, visitor_id, enabled, generation, last_extracted_at, cleared_at, updated_at;

-- name: UpsertVisitorMemorySuppression :exec
INSERT INTO visitor_memory_suppressions (workspace_id, visitor_id, content_hash, memory_key, reason, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, visitor_id, content_hash) DO UPDATE SET
    memory_key = EXCLUDED.memory_key,
    reason = EXCLUDED.reason,
    expires_at = EXCLUDED.expires_at;

-- name: HasActiveMemorySuppression :one
SELECT EXISTS(
    SELECT 1
    FROM visitor_memory_suppressions
    WHERE workspace_id = $1
      AND visitor_id = $2
      AND expires_at > NOW()
      AND (content_hash = $3::text OR ($4::text <> '' AND memory_key = $4::text))
)::boolean AS suppressed;

-- name: DeleteVisitorMemorySuppressionsByVisitor :exec
DELETE FROM visitor_memory_suppressions
WHERE workspace_id = $1 AND visitor_id = $2;

-- name: EnqueueMemoryExtractionJob :exec
INSERT INTO visitor_memory_extraction_jobs (
    conversation_id, workspace_id, visitor_id, generation,
    last_message_at, run_after, status, attempts, last_error, updated_at
) VALUES (
    $1, $2, $3, $4, NOW(), NOW() + ($5::int * INTERVAL '1 second'), 'pending', 0, '', NOW()
)
ON CONFLICT (conversation_id) DO UPDATE SET
    generation = EXCLUDED.generation,
    last_message_at = NOW(),
    run_after = CASE
        WHEN visitor_memory_extraction_jobs.status = 'pending' THEN visitor_memory_extraction_jobs.run_after
        ELSE EXCLUDED.run_after
    END,
    status = CASE
        WHEN visitor_memory_extraction_jobs.status = 'processing' THEN 'processing'
        ELSE 'pending'
    END,
    updated_at = NOW();

-- name: FlushMemoryExtractionJob :exec
INSERT INTO visitor_memory_extraction_jobs (
    conversation_id, workspace_id, visitor_id, generation,
    last_message_at, run_after, status, attempts, last_error, updated_at
) VALUES (
    $1, $2, $3, $4, NOW(), NOW(), 'pending', 0, '', NOW()
)
ON CONFLICT (conversation_id) DO UPDATE SET
    generation = EXCLUDED.generation,
    run_after = LEAST(visitor_memory_extraction_jobs.run_after, NOW()),
    status = CASE
        WHEN visitor_memory_extraction_jobs.status = 'processing' THEN 'processing'
        ELSE 'pending'
    END,
    updated_at = NOW();

-- name: ClaimDueMemoryExtractionJobs :many
WITH due AS (
    SELECT conversation_id
    FROM visitor_memory_extraction_jobs
    WHERE status = 'pending'
      AND run_after <= NOW()
    ORDER BY run_after ASC
    LIMIT $1
    FOR UPDATE SKIP LOCKED
)
UPDATE visitor_memory_extraction_jobs j
SET status = 'processing',
    updated_at = NOW()
FROM due
WHERE j.conversation_id = due.conversation_id
RETURNING j.conversation_id, j.workspace_id, j.visitor_id, j.generation,
          j.last_processed_message_at, j.last_message_at, j.run_after,
          j.status, j.attempts, j.last_error, j.updated_at;

-- name: CompleteMemoryExtractionJob :exec
UPDATE visitor_memory_extraction_jobs
SET last_processed_message_at = GREATEST(last_processed_message_at, $2::timestamptz),
    status = CASE WHEN last_message_at > $2::timestamptz THEN 'pending' ELSE 'idle' END,
    run_after = CASE WHEN last_message_at > $2::timestamptz THEN NOW() + INTERVAL '15 seconds' ELSE run_after END,
    attempts = 0,
    last_error = '',
    updated_at = NOW()
WHERE conversation_id = $1;

-- name: FailMemoryExtractionJob :exec
UPDATE visitor_memory_extraction_jobs
SET attempts = attempts + 1,
    last_error = $2,
    last_processed_message_at = CASE
        WHEN attempts + 1 >= 3 THEN GREATEST(last_processed_message_at, $3::timestamptz)
        ELSE last_processed_message_at
    END,
    status = CASE WHEN attempts + 1 >= 3 THEN 'idle' ELSE 'pending' END,
    run_after = NOW() + (LEAST(attempts + 1, 3) * INTERVAL '30 seconds'),
    updated_at = NOW()
WHERE conversation_id = $1;

-- name: ResetMemoryExtractionJobsForVisitor :exec
UPDATE visitor_memory_extraction_jobs
SET generation = $3,
    last_processed_message_at = NOW(),
    last_message_at = NOW(),
    status = 'idle',
    attempts = 0,
    last_error = '',
    updated_at = NOW()
WHERE workspace_id = $1 AND visitor_id = $2;

-- name: ListConversationMessagesSince :many
SELECT id, conversation_id, workspace_id, role, sender_id, content, metadata, created_at
FROM messages
WHERE conversation_id = $1
  AND workspace_id = $2
  AND created_at > $3::timestamptz
ORDER BY created_at ASC
LIMIT $4;

-- name: GetCompactionCheckpoint :one
SELECT conversation_id, workspace_id, covered_until, covered_message_count, summary, degraded, updated_at
FROM conversation_compaction_checkpoints
WHERE conversation_id = $1 AND workspace_id = $2;

-- name: UpsertCompactionCheckpoint :one
INSERT INTO conversation_compaction_checkpoints (
    conversation_id, workspace_id, covered_until, covered_message_count, summary, degraded, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (conversation_id) DO UPDATE SET
    covered_until = EXCLUDED.covered_until,
    covered_message_count = EXCLUDED.covered_message_count,
    summary = EXCLUDED.summary,
    degraded = EXCLUDED.degraded,
    updated_at = NOW()
RETURNING conversation_id, workspace_id, covered_until, covered_message_count, summary, degraded, updated_at;

-- name: DeleteCompactionCheckpoint :exec
DELETE FROM conversation_compaction_checkpoints
WHERE conversation_id = $1 AND workspace_id = $2;
