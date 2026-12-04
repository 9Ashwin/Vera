DROP INDEX IF EXISTS idx_agent_runs_visitor_day;

ALTER TABLE agent_runs
    DROP COLUMN IF EXISTS cache_hit,
    DROP COLUMN IF EXISTS estimated_cost_usd,
    DROP COLUMN IF EXISTS visitor_id;

DROP INDEX IF EXISTS idx_semantic_cache_embedding;
DROP INDEX IF EXISTS idx_semantic_cache_lookup;
DROP TABLE IF EXISTS semantic_cache_entries;

DROP INDEX IF EXISTS idx_csat_surveys_ws_submitted;
DROP TABLE IF EXISTS csat_surveys;

DROP INDEX IF EXISTS idx_approvals_pending_expires;

ALTER TABLE approvals
    DROP COLUMN IF EXISTS executed_at,
    DROP COLUMN IF EXISTS execution_attempts,
    DROP COLUMN IF EXISTS execution_error,
    DROP COLUMN IF EXISTS execution_status,
    DROP COLUMN IF EXISTS expires_at;

ALTER TABLE workspace_settings
    DROP COLUMN IF EXISTS visitor_daily_turn_quota,
    DROP COLUMN IF EXISTS daily_token_quota,
    DROP COLUMN IF EXISTS kb_generation,
    DROP COLUMN IF EXISTS semantic_cache_enabled,
    DROP COLUMN IF EXISTS approval_timeout_minutes,
    DROP COLUMN IF EXISTS sensitive_words,
    DROP COLUMN IF EXISTS pii_masking_enabled;
