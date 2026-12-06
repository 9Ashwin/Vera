-- ADK-Go v2 Native Session Rotation & Cleanup of Governed Visitor Memory / Custom Compaction / Internal Notes

-- 1. Rotate active_adk_session_id on conversations for non-destructive clear-context
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS active_adk_session_id TEXT NOT NULL DEFAULT gen_random_uuid()::text;

UPDATE conversations
SET active_adk_session_id = id::text;

-- 2. Purge legacy internal-note messages before removing read-side visibility filters
DELETE FROM messages
WHERE metadata->>'visibility' = 'internal';

-- 3. Drop obsolete governed visitor memory and custom compaction tables
DROP TABLE IF EXISTS visitor_memory_extraction_jobs;
DROP TABLE IF EXISTS visitor_memory_suppressions;
DROP TABLE IF EXISTS visitor_memory_states;
DROP TABLE IF EXISTS visitor_memories;
DROP TABLE IF EXISTS conversation_compaction_checkpoints;

-- 4. Drop obsolete governed memory settings and profile switch columns
ALTER TABLE workspace_settings
    DROP COLUMN IF EXISTS memory_mode,
    DROP COLUMN IF EXISTS memory_extract_delay_seconds,
    DROP COLUMN IF EXISTS memory_vector_recall,
    DROP COLUMN IF EXISTS memory_instructions;

ALTER TABLE agent_profiles
    DROP COLUMN IF EXISTS memory_enabled;

-- 5. Scrub retired search_visitor_memory tool from existing agent profiles
UPDATE agent_profiles
SET allowed_tools = allowed_tools - 'search_visitor_memory'
WHERE allowed_tools ? 'search_visitor_memory';
