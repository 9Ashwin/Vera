-- Non-destructive AI Context Clearance Barrier & Real-Time Visitor Insights / Activity Trail

-- 1. Lossless AI context reset watermark on conversations (preserves audit history while resetting LLM window)
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS context_cleared_at TIMESTAMPTZ;

-- 2. Real-time visitor emotion / satisfaction / intent insight snapshot
CREATE TABLE IF NOT EXISTS visitor_insights (
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    emotion_score INT NOT NULL DEFAULT 3 CHECK (emotion_score >= 1 AND emotion_score <= 5),
    satisfaction_estimate INT NOT NULL DEFAULT 3 CHECK (satisfaction_estimate >= 1 AND satisfaction_estimate <= 5),
    intent TEXT NOT NULL DEFAULT 'inquiry',
    summary TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, visitor_id)
);

-- 3. Pre-chat & in-session visitor browsing/product activity trail
CREATE TABLE IF NOT EXISTS visitor_activities (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL DEFAULT 'page_view',
    title TEXT NOT NULL DEFAULT '',
    page_url TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_visitor_activities_ws_visitor
    ON visitor_activities (workspace_id, visitor_id, created_at DESC);
