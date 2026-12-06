-- Rollback ADK-Go v2 Native Session Rotation & Cleanup

ALTER TABLE agent_profiles
    ADD COLUMN IF NOT EXISTS memory_enabled BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS memory_mode TEXT NOT NULL DEFAULT 'auto' CHECK (memory_mode IN ('off', 'rules_only', 'auto')),
    ADD COLUMN IF NOT EXISTS memory_extract_delay_seconds INT NOT NULL DEFAULT 60 CHECK (memory_extract_delay_seconds >= 0 AND memory_extract_delay_seconds <= 3600),
    ADD COLUMN IF NOT EXISTS memory_vector_recall BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS memory_instructions TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS conversation_compaction_checkpoints (
    conversation_id UUID PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    covered_until TIMESTAMPTZ NOT NULL,
    covered_message_count INT NOT NULL DEFAULT 0,
    summary TEXT NOT NULL,
    degraded BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS visitor_memories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    category TEXT NOT NULL DEFAULT 'fact' CHECK (category IN ('profile', 'preference', 'fact', 'invoice', 'risk')),
    content TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'operator')),
    confidence DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    memory_key TEXT NOT NULL DEFAULT '',
    tier TEXT NOT NULL DEFAULT 'stable' CHECK (tier IN ('stable', 'ephemeral')),
    expires_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending', 'superseded', 'archived')),
    superseded_by UUID REFERENCES visitor_memories(id) ON DELETE SET NULL,
    embedding VECTOR(1536),
    generation INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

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

ALTER TABLE conversations
    DROP COLUMN IF EXISTS active_adk_session_id;
