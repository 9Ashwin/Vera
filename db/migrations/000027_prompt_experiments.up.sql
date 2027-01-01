-- Durable prompt optimization experiments (ExperimentManager state) so approvals,
-- promotions, and rollbacks remain queryable across service restarts.
CREATE TABLE IF NOT EXISTS prompt_experiments (
    id TEXT PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    objective TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL
        CHECK (status IN ('draft', 'validated', 'approved', 'promoted', 'rejected', 'rolled_back')),
    verdict TEXT NOT NULL DEFAULT ''
        CHECK (verdict IN ('', 'PROMOTE', 'RETEST', 'REJECT')),
    verdict_reason TEXT NOT NULL DEFAULT '',
    baseline_prompt JSONB NOT NULL,
    candidate_prompt JSONB NOT NULL,
    baseline_metrics JSONB,
    candidate_metrics JSONB,
    approval JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_prompt_experiments_workspace_updated
    ON prompt_experiments (workspace_id, updated_at DESC);
