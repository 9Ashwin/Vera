DROP TABLE IF EXISTS conversation_compaction_checkpoints;

ALTER TABLE agent_profiles
    DROP COLUMN IF EXISTS memory_enabled;

ALTER TABLE workspace_settings
    DROP COLUMN IF EXISTS memory_instructions,
    DROP COLUMN IF EXISTS memory_vector_recall,
    DROP COLUMN IF EXISTS memory_extract_delay_seconds,
    DROP COLUMN IF EXISTS memory_mode;

DROP INDEX IF EXISTS idx_visitor_memory_suppressions_expiry;
DROP TABLE IF EXISTS visitor_memory_suppressions;

DROP INDEX IF EXISTS idx_visitor_memory_jobs_due;
DROP TABLE IF EXISTS visitor_memory_extraction_jobs;

DROP TABLE IF EXISTS visitor_memory_states;

DROP INDEX IF EXISTS idx_visitor_memories_ws_visitor_status;
DROP INDEX IF EXISTS uq_visitor_memories_active_key;

ALTER TABLE visitor_memories
    DROP COLUMN IF EXISTS generation,
    DROP COLUMN IF EXISTS embedding,
    DROP COLUMN IF EXISTS superseded_by,
    DROP COLUMN IF EXISTS status;

CREATE UNIQUE INDEX IF NOT EXISTS uq_visitor_memories_active_key
    ON visitor_memories (workspace_id, visitor_id, memory_key)
    WHERE memory_key <> '';

ALTER TABLE visitor_memories
    DROP CONSTRAINT IF EXISTS visitor_memories_category_check;

ALTER TABLE visitor_memories
    ADD CONSTRAINT visitor_memories_category_check
    CHECK (category IN ('preference', 'fact', 'invoice', 'risk'));
