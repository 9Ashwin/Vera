-- Event-Driven ACD (Automatic Call/Chat Distribution) Capacity & Routing Settings

-- 1. Operator concurrency limit & skill group eligibility
ALTER TABLE operators
    ADD COLUMN IF NOT EXISTS max_concurrent_chats INT NOT NULL DEFAULT 5 CHECK (max_concurrent_chats >= 1 AND max_concurrent_chats <= 50),
    ADD COLUMN IF NOT EXISTS skill_groups TEXT[] NOT NULL DEFAULT ARRAY['general']::text[];

-- 2. Workspace toggle for automatic queue distribution
ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS auto_assign_enabled BOOLEAN NOT NULL DEFAULT FALSE;

-- 3. Fast FIFO lookup for unassigned waiting conversations & active operator load counting
CREATE INDEX IF NOT EXISTS idx_conversations_acd_queue
    ON conversations (workspace_id, status, assigned_operator_id, updated_at ASC)
    WHERE status = 'human_handling';
