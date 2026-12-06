-- Vera 2.0 ADK-Native Runtime Persistence Queries
-- Covers adk_sessions, adk_events, adk_app_states, adk_user_states, adk_artifacts, adk_memories, and adk_runtime_fences.

-- ============================================================================
-- ADK Sessions
-- ============================================================================

-- name: CreateADKSession :one
INSERT INTO adk_sessions (app_name, user_id, session_id, conversation_id, state, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING app_name, user_id, session_id, conversation_id, state, created_at, updated_at;

-- name: EnsureADKSession :exec
INSERT INTO adk_sessions (app_name, user_id, session_id, conversation_id, state, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (app_name, user_id, session_id) DO NOTHING;

-- name: GetADKSession :one
SELECT app_name, user_id, session_id, conversation_id, state, created_at, updated_at
FROM adk_sessions
WHERE app_name = $1 AND user_id = $2 AND session_id = $3;

-- name: GetADKSessionForUpdate :one
SELECT app_name, user_id, session_id, conversation_id, state, created_at, updated_at
FROM adk_sessions
WHERE app_name = $1 AND user_id = $2 AND session_id = $3
FOR UPDATE;

-- name: ListADKSessions :many
SELECT app_name, user_id, session_id, conversation_id, state, created_at, updated_at
FROM adk_sessions
WHERE app_name = $1
  AND (sqlc.arg(user_id)::text = '' OR user_id = sqlc.arg(user_id)::text)
ORDER BY updated_at ASC, user_id ASC, session_id ASC;

-- name: UpdateADKSessionState :one
UPDATE adk_sessions
SET state = $4,
    updated_at = $5
WHERE app_name = $1 AND user_id = $2 AND session_id = $3
RETURNING app_name, user_id, session_id, conversation_id, state, created_at, updated_at;

-- name: DeleteADKSession :execrows
DELETE FROM adk_sessions
WHERE app_name = $1 AND user_id = $2 AND session_id = $3;

-- ============================================================================
-- ADK Events
-- ============================================================================

-- name: InsertADKEvent :one
INSERT INTO adk_events (app_name, user_id, session_id, event_id, author, invocation_id, branch, event_timestamp, payload)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING app_name, user_id, session_id, event_id, author, invocation_id, branch, event_timestamp, payload, seq;

-- name: ListADKEvents :many
SELECT app_name, user_id, session_id, event_id, author, invocation_id, branch, event_timestamp, payload, seq
FROM adk_events
WHERE app_name = $1
  AND user_id = $2
  AND session_id = $3
  AND (sqlc.narg(after_timestamp)::timestamptz IS NULL OR event_timestamp >= sqlc.narg(after_timestamp)::timestamptz)
ORDER BY event_timestamp ASC, seq ASC;

-- name: ListRecentADKEvents :many
SELECT app_name, user_id, session_id, event_id, author, invocation_id, branch, event_timestamp, payload, seq
FROM adk_events
WHERE app_name = $1
  AND user_id = $2
  AND session_id = $3
  AND (sqlc.narg(after_timestamp)::timestamptz IS NULL OR event_timestamp >= sqlc.narg(after_timestamp)::timestamptz)
ORDER BY event_timestamp DESC, seq DESC
LIMIT $4;

-- name: DeleteADKEventsBySession :execrows
DELETE FROM adk_events
WHERE app_name = $1 AND user_id = $2 AND session_id = $3;

-- ============================================================================
-- ADK App & User States
-- ============================================================================

-- name: GetADKAppState :one
SELECT app_name, state, updated_at
FROM adk_app_states
WHERE app_name = $1;

-- name: GetADKAppStateForUpdate :one
SELECT app_name, state, updated_at
FROM adk_app_states
WHERE app_name = $1
FOR UPDATE;

-- name: UpsertADKAppState :one
INSERT INTO adk_app_states (app_name, state, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (app_name) DO UPDATE SET
    state = EXCLUDED.state,
    updated_at = EXCLUDED.updated_at
RETURNING app_name, state, updated_at;

-- name: GetADKUserState :one
SELECT app_name, user_id, state, updated_at
FROM adk_user_states
WHERE app_name = $1 AND user_id = $2;

-- name: GetADKUserStateForUpdate :one
SELECT app_name, user_id, state, updated_at
FROM adk_user_states
WHERE app_name = $1 AND user_id = $2
FOR UPDATE;

-- name: ListADKUserStatesByApp :many
SELECT app_name, user_id, state, updated_at
FROM adk_user_states
WHERE app_name = $1;

-- name: UpsertADKUserState :one
INSERT INTO adk_user_states (app_name, user_id, state, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (app_name, user_id) DO UPDATE SET
    state = EXCLUDED.state,
    updated_at = EXCLUDED.updated_at
RETURNING app_name, user_id, state, updated_at;

-- ============================================================================
-- ADK Artifacts
-- ============================================================================

-- name: GetMaxADKArtifactVersion :one
SELECT COALESCE(MAX(version), -1)::bigint AS max_version
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4;

-- name: InsertADKArtifact :one
INSERT INTO adk_artifacts (app_name, user_id, session_id, filename, version, mime_type, payload, custom_metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING app_name, user_id, session_id, filename, version, mime_type, payload, custom_metadata, created_at;

-- name: GetADKArtifactByVersion :one
SELECT app_name, user_id, session_id, filename, version, mime_type, payload, custom_metadata, created_at
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4 AND version = $5;

-- name: GetLatestADKArtifact :one
SELECT app_name, user_id, session_id, filename, version, mime_type, payload, custom_metadata, created_at
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4
ORDER BY version DESC
LIMIT 1;

-- name: GetADKArtifactVersionMeta :one
SELECT app_name, user_id, session_id, filename, version, mime_type, custom_metadata, created_at
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4 AND version = $5;

-- name: GetLatestADKArtifactVersionMeta :one
SELECT app_name, user_id, session_id, filename, version, mime_type, custom_metadata, created_at
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4
ORDER BY version DESC
LIMIT 1;

-- name: ListADKArtifactVersions :many
SELECT version
FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4
ORDER BY version ASC;

-- name: ListADKArtifactFilenames :many
SELECT DISTINCT filename
FROM adk_artifacts
WHERE app_name = $1
  AND user_id = $2
  AND (session_id = $3 OR session_id = '')
ORDER BY filename ASC;

-- name: DeleteADKArtifactVersion :execrows
DELETE FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4 AND version = $5;

-- name: DeleteADKArtifactAllVersions :execrows
DELETE FROM adk_artifacts
WHERE app_name = $1 AND user_id = $2 AND session_id = $3 AND filename = $4;

-- ============================================================================
-- ADK Memories
-- ============================================================================

-- name: InsertADKMemory :one
INSERT INTO adk_memories (app_name, user_id, session_id, author, event_timestamp, content_text, content_json, event_id, custom_metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, app_name, user_id, session_id, author, event_timestamp, content_text, content_json, created_at, event_id, custom_metadata;

-- name: UpsertADKMemoryByEvent :one
INSERT INTO adk_memories (app_name, user_id, session_id, author, event_timestamp, content_text, content_json, event_id, custom_metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (app_name, user_id, session_id, event_id) WHERE event_id <> ''
DO UPDATE SET
    author = EXCLUDED.author,
    event_timestamp = EXCLUDED.event_timestamp,
    content_text = EXCLUDED.content_text,
    content_json = EXCLUDED.content_json,
    custom_metadata = EXCLUDED.custom_metadata
RETURNING id, app_name, user_id, session_id, author, event_timestamp, content_text, content_json, created_at, event_id, custom_metadata;

-- name: SearchADKMemories :many
SELECT id, app_name, user_id, session_id, author, event_timestamp, content_text, content_json, created_at, event_id, custom_metadata
FROM adk_memories
WHERE app_name = $1
  AND user_id = $2
  AND (sqlc.arg(query)::text = '' OR content_text ILIKE '%' || sqlc.arg(query)::text || '%')
ORDER BY event_timestamp DESC, id DESC
LIMIT $3;

-- name: ListADKMemoriesByUser :many
SELECT id, app_name, user_id, session_id, author, event_timestamp, content_text, content_json, created_at, event_id, custom_metadata
FROM adk_memories
WHERE app_name = $1
  AND user_id = $2
ORDER BY event_timestamp DESC, id DESC
LIMIT $3;

-- name: DeleteADKMemoriesBySession :execrows
DELETE FROM adk_memories
WHERE app_name = $1 AND user_id = $2 AND session_id = $3;

-- ============================================================================
-- ADK Runtime Persistence Fences
-- ============================================================================

-- name: RegisterRuntimeFence :one
INSERT INTO adk_runtime_fences (
    workspace_id, conversation_id, generation_id, run_id, status, context_cleared_watermark, tombstoned_at, created_at, updated_at
)
SELECT c.workspace_id, c.id, 1, $3, 'active', c.context_cleared_at, NULL, NOW(), NOW()
FROM conversations c
WHERE c.workspace_id = $1 AND c.id = $2
ON CONFLICT (workspace_id, conversation_id) DO UPDATE SET
    generation_id = adk_runtime_fences.generation_id + 1,
    run_id = EXCLUDED.run_id,
    status = 'active',
    context_cleared_watermark = EXCLUDED.context_cleared_watermark,
    tombstoned_at = NULL,
    updated_at = NOW()
RETURNING workspace_id, conversation_id, generation_id, run_id, status, context_cleared_watermark, tombstoned_at, created_at, updated_at;

-- name: TombstoneRuntimeFence :one
INSERT INTO adk_runtime_fences (
    workspace_id, conversation_id, generation_id, run_id, status, context_cleared_watermark, tombstoned_at, created_at, updated_at
)
SELECT c.workspace_id, c.id, 1, '', 'tombstoned', c.context_cleared_at, NOW(), NOW(), NOW()
FROM conversations c
WHERE c.workspace_id = $1 AND c.id = $2
ON CONFLICT (workspace_id, conversation_id) DO UPDATE SET
    generation_id = adk_runtime_fences.generation_id + 1,
    status = 'tombstoned',
    tombstoned_at = NOW(),
    updated_at = NOW()
RETURNING workspace_id, conversation_id, generation_id, run_id, status, context_cleared_watermark, tombstoned_at, created_at, updated_at;

-- name: GetRuntimeFence :one
SELECT workspace_id, conversation_id, generation_id, run_id, status, context_cleared_watermark, tombstoned_at, created_at, updated_at
FROM adk_runtime_fences
WHERE workspace_id = $1 AND conversation_id = $2;

-- name: VerifyRuntimeFence :one
SELECT f.workspace_id, f.conversation_id, f.generation_id, f.run_id, f.status,
       f.context_cleared_watermark, c.status AS conversation_status, c.context_cleared_at
FROM adk_runtime_fences f
JOIN conversations c
  ON c.id = f.conversation_id AND c.workspace_id = f.workspace_id
WHERE f.workspace_id = $1
  AND f.conversation_id = $2
  AND f.generation_id = $3
  AND f.status = 'active'
  AND f.tombstoned_at IS NULL
  AND c.context_cleared_at IS NOT DISTINCT FROM f.context_cleared_watermark;

-- name: LockAndVerifyRuntimeFence :one
SELECT f.workspace_id, f.conversation_id, f.generation_id, f.run_id, f.status,
       f.context_cleared_watermark, c.status AS conversation_status, c.context_cleared_at
FROM adk_runtime_fences f
JOIN conversations c
  ON c.id = f.conversation_id AND c.workspace_id = f.workspace_id
WHERE f.workspace_id = $1
  AND f.conversation_id = $2
  AND f.generation_id = $3
  AND f.status = 'active'
  AND f.tombstoned_at IS NULL
  AND c.context_cleared_at IS NOT DISTINCT FROM f.context_cleared_watermark
FOR SHARE OF f;

-- name: CheckConversationExistsInWorkspace :one
SELECT id, workspace_id, status, context_cleared_at
FROM conversations
WHERE id = $1 AND workspace_id = $2;
