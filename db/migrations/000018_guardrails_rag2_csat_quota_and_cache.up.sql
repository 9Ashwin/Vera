-- Runtime Guardrails (PII Masking & Sensitive Words), RAG 2.0 KB Generation,
-- Approval Timeout & Execution State Tracking, Persistent CSAT Surveys,
-- Read-Only Semantic Cache, Token/Turn Quotas, and Run Cost Attribution

-- 1. Workspace governance settings for guardrails, cache, approval SLA, and quotas
ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS pii_masking_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS sensitive_words JSONB NOT NULL DEFAULT '[]'::JSONB,
    ADD COLUMN IF NOT EXISTS approval_timeout_minutes INT NOT NULL DEFAULT 1440,
    ADD COLUMN IF NOT EXISTS semantic_cache_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS kb_generation INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS daily_token_quota BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS visitor_daily_turn_quota INT NOT NULL DEFAULT 0;

-- 2. Approval expiration & separate payment/action execution tracking
ALTER TABLE approvals
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS execution_status TEXT NOT NULL DEFAULT 'not_started'
        CHECK (execution_status IN ('not_started', 'succeeded', 'failed', 'uncertain')),
    ADD COLUMN IF NOT EXISTS execution_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS execution_attempts INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS executed_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_approvals_pending_expires
    ON approvals (expires_at)
    WHERE status = 'pending' AND expires_at IS NOT NULL;

-- 3. Persistent CSAT invitations & submissions tied to resolved conversations
CREATE TABLE IF NOT EXISTS csat_surveys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'invited' CHECK (status IN ('invited', 'submitted')),
    score INT CHECK (score IS NULL OR (score >= 1 AND score <= 5)),
    comment TEXT NOT NULL DEFAULT '',
    invited_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at TIMESTAMPTZ,
    UNIQUE (workspace_id, conversation_id)
);

CREATE INDEX IF NOT EXISTS idx_csat_surveys_ws_submitted
    ON csat_surveys (workspace_id, status, submitted_at DESC);

-- 4. Generation-fenced read-only semantic cache for general policy FAQs
CREATE TABLE IF NOT EXISTS semantic_cache_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    profile_slug TEXT NOT NULL DEFAULT '',
    kb_generation INT NOT NULL DEFAULT 1,
    query_hash TEXT NOT NULL,
    query_text TEXT NOT NULL,
    response_text TEXT NOT NULL,
    citations JSONB NOT NULL DEFAULT '[]'::JSONB,
    embedding VECTOR(1536),
    hit_count INT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, profile_slug, kb_generation, query_hash)
);

CREATE INDEX IF NOT EXISTS idx_semantic_cache_lookup
    ON semantic_cache_entries (workspace_id, profile_slug, kb_generation, expires_at);

CREATE INDEX IF NOT EXISTS idx_semantic_cache_embedding
    ON semantic_cache_entries USING hnsw (embedding vector_cosine_ops)
    WHERE embedding IS NOT NULL;

-- 5. Per-visitor attribution, estimated USD cost, and cache hit tracking on agent_runs
ALTER TABLE agent_runs
    ADD COLUMN IF NOT EXISTS visitor_id UUID,
    ADD COLUMN IF NOT EXISTS estimated_cost_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cache_hit BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_agent_runs_visitor_day
    ON agent_runs (workspace_id, visitor_id, created_at DESC)
    WHERE visitor_id IS NOT NULL;
