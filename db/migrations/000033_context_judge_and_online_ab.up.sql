-- Append recall_conversation_detail to all existing agent_profiles so three-tier context
-- compaction recall works immediately on already-seeded workspaces.
UPDATE agent_profiles
SET allowed_tools = (
    SELECT jsonb_agg(DISTINCT tool_name)
    FROM (
        SELECT jsonb_array_elements_text(allowed_tools) AS tool_name
        UNION ALL
        SELECT 'recall_conversation_detail'
    ) AS merged
)
WHERE jsonb_typeof(allowed_tools) = 'array';

-- Allow online sticky A/B experimentation status on prompt_experiments.
ALTER TABLE prompt_experiments
    DROP CONSTRAINT IF EXISTS prompt_experiments_status_check;

ALTER TABLE prompt_experiments
    ADD CONSTRAINT prompt_experiments_status_check
    CHECK (status IN ('draft', 'validated', 'approved', 'experiment_running', 'promoted', 'rejected', 'rolled_back'));

-- Evidence-gated root-cause Judge investigations with counterfactual replay verdicts.
CREATE TABLE IF NOT EXISTS judge_investigations (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    eval_run_id     UUID REFERENCES eval_runs(id) ON DELETE SET NULL,
    case_key        TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'completed',
    verified_bucket TEXT NOT NULL DEFAULT '',
    report          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_judge_investigations_workspace_created
    ON judge_investigations (workspace_id, created_at DESC);

-- Conversation-sticky online prompt A/B assignments.
CREATE TABLE IF NOT EXISTS prompt_ab_assignments (
    experiment_id   TEXT NOT NULL REFERENCES prompt_experiments(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    workspace_id    UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    variant         TEXT NOT NULL CHECK (variant IN ('A', 'B')),
    visitor_id      UUID,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (experiment_id, conversation_id)
);

CREATE INDEX IF NOT EXISTS idx_prompt_ab_assignments_workspace_exp
    ON prompt_ab_assignments (workspace_id, experiment_id, created_at DESC);
