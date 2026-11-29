DROP TABLE IF EXISTS canned_responses;

DROP INDEX IF EXISTS idx_visitor_memories_expiry;
DROP INDEX IF EXISTS uq_visitor_memories_active_key;

ALTER TABLE visitor_memories
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS tier,
    DROP COLUMN IF EXISTS memory_key;
