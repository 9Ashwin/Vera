-- Governed Visitor Memory v2 (profile/status/superseded chain/pgvector/suppressions/extraction queue)
-- + Workspace/Agent memory controls + Persistent Conversation Compaction Checkpoints

-- 1. Upgrade visitor_memories with profile category, status lifecycle, superseded chain, embedding, and generation fence
ALTER TABLE visitor_memories
    DROP CONSTRAINT IF EXISTS visitor_memories_category_check;

ALTER TABLE visitor_memories
    ADD CONSTRAINT visitor_memories_category_check
    CHECK (category IN ('profile', 'preference', 'fact', 'invoice', 'risk'));

ALTER TABLE visitor_memories
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending', 'superseded', 'archived')),
    ADD COLUMN IF NOT EXISTS superseded_by UUID REFERENCES visitor_memories(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS embedding VECTOR(1536),
    ADD COLUMN IF NOT EXISTS generation INT NOT NULL DEFAULT 1;

DROP INDEX IF EXISTS uq_visitor_memories_active_key;
CREATE UNIQUE INDEX IF NOT EXISTS uq_visitor_memories_active_key
    ON visitor_memories (workspace_id, visitor_id, memory_key)
    WHERE memory_key <> '' AND status = 'active';

CREATE INDEX IF NOT EXISTS idx_visitor_memories_ws_visitor_status
    ON visitor_memories (workspace_id, visitor_id, status, updated_at DESC);

-- 2. Per-visitor memory governance state (enable switch & write-generation fence for compliant clears)
CREATE TABLE IF NOT EXISTS visitor_memory_states (
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    generation INT NOT NULL DEFAULT 1,
    last_extracted_at TIMESTAMPTZ,
    cleared_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, visitor_id)
);

-- 3. Debounced per-conversation LLM distillation cursor & queue
CREATE TABLE IF NOT EXISTS visitor_memory_extraction_jobs (
    conversation_id UUID PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    generation INT NOT NULL DEFAULT 1,
    last_processed_message_at TIMESTAMPTZ NOT NULL DEFAULT '1970-01-01T00:00:00Z'::timestamptz,
    last_message_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    run_after TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'idle')),
    attempts INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_visitor_memory_jobs_due
    ON visitor_memory_extraction_jobs (status, run_after ASC)
    WHERE status = 'pending';

-- 4. Suppression ledger for rejected / deleted memories so background distillation does not resurrect them
CREATE TABLE IF NOT EXISTS visitor_memory_suppressions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    content_hash TEXT NOT NULL,
    memory_key TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT 'deleted',
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, visitor_id, content_hash)
);

CREATE INDEX IF NOT EXISTS idx_visitor_memory_suppressions_expiry
    ON visitor_memory_suppressions (workspace_id, visitor_id, expires_at);

-- 5. Workspace-level memory configuration
ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS memory_mode TEXT NOT NULL DEFAULT 'auto' CHECK (memory_mode IN ('off', 'rules_only', 'auto')),
    ADD COLUMN IF NOT EXISTS memory_extract_delay_seconds INT NOT NULL DEFAULT 60 CHECK (memory_extract_delay_seconds >= 0 AND memory_extract_delay_seconds <= 3600),
    ADD COLUMN IF NOT EXISTS memory_vector_recall BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS memory_instructions TEXT NOT NULL DEFAULT '';

-- 6. Agent-Profile-level memory switch
ALTER TABLE agent_profiles
    ADD COLUMN IF NOT EXISTS memory_enabled BOOLEAN NOT NULL DEFAULT TRUE;

-- 7. Persistent rolling conversation compaction checkpoints
CREATE TABLE IF NOT EXISTS conversation_compaction_checkpoints (
    conversation_id UUID PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    covered_until TIMESTAMPTZ NOT NULL,
    covered_message_count INT NOT NULL DEFAULT 0,
    summary TEXT NOT NULL,
    degraded BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
