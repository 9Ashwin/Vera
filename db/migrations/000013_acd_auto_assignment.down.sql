-- Rollback Migration 000013

DROP INDEX IF EXISTS idx_conversations_acd_queue;

ALTER TABLE workspace_settings
    DROP COLUMN IF EXISTS auto_assign_enabled;

ALTER TABLE operators
    DROP COLUMN IF EXISTS skill_groups,
    DROP COLUMN IF EXISTS max_concurrent_chats;
