-- Governed Visitor Memory (tier, conflict key, TTL expiry) & Operator Canned Responses (/shortcuts)

-- 1. Upgrade visitor_memories with governance metadata (keyed conflict resolution + stable/ephemeral tier + TTL)
ALTER TABLE visitor_memories
    ADD COLUMN IF NOT EXISTS memory_key TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tier TEXT NOT NULL DEFAULT 'stable' CHECK (tier IN ('stable', 'ephemeral')),
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ;

CREATE UNIQUE INDEX IF NOT EXISTS uq_visitor_memories_active_key
    ON visitor_memories (workspace_id, visitor_id, memory_key)
    WHERE memory_key <> '';

CREATE INDEX IF NOT EXISTS idx_visitor_memories_expiry
    ON visitor_memories (workspace_id, visitor_id, expires_at)
    WHERE expires_at IS NOT NULL;

-- 2. Operator Canned Responses (/short_code quick reply templates)
CREATE TABLE IF NOT EXISTS canned_responses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    short_code TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'general',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, short_code)
);

CREATE INDEX IF NOT EXISTS idx_canned_responses_ws
    ON canned_responses (workspace_id, short_code);
