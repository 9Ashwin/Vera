-- 1. Durable asynchronous support jobs for restart recovery and Desk task tracking.
CREATE TABLE IF NOT EXISTS support_jobs (
    id TEXT PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::JSONB,
    check_interval_seconds INTEGER NOT NULL DEFAULT 30,
    deadline TIMESTAMPTZ,
    revision INTEGER NOT NULL DEFAULT 1,
    plan_version INTEGER NOT NULL DEFAULT 1,
    replan_count INTEGER NOT NULL DEFAULT 0,
    last_replan_reason TEXT NOT NULL DEFAULT '',
    last_scan_at TIMESTAMPTZ,
    next_scan_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    result_summary TEXT NOT NULL DEFAULT '',
    logs JSONB NOT NULL DEFAULT '[]'::JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_support_jobs_workspace_updated
    ON support_jobs (workspace_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_support_jobs_due
    ON support_jobs (status, next_scan_at)
    WHERE status = 'running';
