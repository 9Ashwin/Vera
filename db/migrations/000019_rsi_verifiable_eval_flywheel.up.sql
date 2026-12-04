-- Zero-Human Pure Automated RSI & Meituan-Aligned Verifiable Eval Flywheel

-- 1. Dataset Splits, Tool DAG Assertions, Binary Atomic Rubric Checks, & Tool-Fact Grounding on eval_cases
ALTER TABLE eval_cases
    ADD COLUMN IF NOT EXISTS split TEXT NOT NULL DEFAULT 'golden'
        CHECK (split IN ('golden', 'regression', 'holdout', 'challenge')),
    ADD COLUMN IF NOT EXISTS tool_calls_dag JSONB NOT NULL DEFAULT '[]'::JSONB,
    ADD COLUMN IF NOT EXISTS rubric_checks JSONB NOT NULL DEFAULT '[]'::JSONB,
    ADD COLUMN IF NOT EXISTS fact_grounding_enabled BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_eval_cases_dataset_split
    ON eval_cases (dataset_id, split, created_at ASC);

-- 2. Multi-Trial Pass@k / Pass^k, Split Pass Rates, Tool Efficiency, & Skill Overrides on eval_runs
ALTER TABLE eval_runs
    ADD COLUMN IF NOT EXISTS trials INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS pass_at_k DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pass_pow_k DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS splits TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    ADD COLUMN IF NOT EXISTS holdout_pass_rate DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS challenge_pass_rate DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS avg_tool_calls DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS redundant_tool_calls INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS skill_overrides JSONB NOT NULL DEFAULT '{}'::JSONB;

-- 3. Per-Case Multi-Trial Outcomes, Full Ordered Tool Sequence, & Atomic Binary Checks on eval_case_results
ALTER TABLE eval_case_results
    ADD COLUMN IF NOT EXISTS split TEXT NOT NULL DEFAULT 'golden',
    ADD COLUMN IF NOT EXISTS trials_run INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS trials_passed INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tool_sequence TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    ADD COLUMN IF NOT EXISTS atomic_checks JSONB NOT NULL DEFAULT '[]'::JSONB;

-- 4. Automated RSI Evolution Cycles Ledger
CREATE TABLE IF NOT EXISTS rsi_cycles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    dataset_id UUID NOT NULL REFERENCES eval_datasets(id) ON DELETE CASCADE,
    trigger_kind TEXT NOT NULL DEFAULT 'manual',
    status TEXT NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'promoted', 'rejected', 'no_failures', 'failed')),
    baseline_run_id UUID REFERENCES eval_runs(id) ON DELETE SET NULL,
    candidate_run_id UUID REFERENCES eval_runs(id) ON DELETE SET NULL,
    holdout_baseline_run_id UUID REFERENCES eval_runs(id) ON DELETE SET NULL,
    holdout_candidate_run_id UUID REFERENCES eval_runs(id) ON DELETE SET NULL,
    calibration_passed BOOLEAN NOT NULL DEFAULT FALSE,
    calibration_catch_rate DOUBLE PRECISION NOT NULL DEFAULT 0,
    failure_buckets JSONB NOT NULL DEFAULT '{}'::JSONB,
    patch_target_kind TEXT NOT NULL DEFAULT 'none',
    patch_target_slug TEXT NOT NULL DEFAULT '',
    patch_summary TEXT NOT NULL DEFAULT '',
    patch_before TEXT NOT NULL DEFAULT '',
    patch_after TEXT NOT NULL DEFAULT '',
    gate_report JSONB NOT NULL DEFAULT '{}'::JSONB,
    auto_promoted BOOLEAN NOT NULL DEFAULT FALSE,
    rolled_back BOOLEAN NOT NULL DEFAULT FALSE,
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_rsi_cycles_ws_created
    ON rsi_cycles (workspace_id, created_at DESC);

-- 5. Immutable Artifact Revision History for Patrol Auto-Rollback
CREATE TABLE IF NOT EXISTS rsi_artifact_revisions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    cycle_id UUID REFERENCES rsi_cycles(id) ON DELETE SET NULL,
    artifact_kind TEXT NOT NULL
        CHECK (artifact_kind IN ('workspace_skill', 'agent_profile_prompt', 'knowledge_faq')),
    artifact_slug TEXT NOT NULL,
    version_num INT NOT NULL DEFAULT 1,
    previous_content TEXT NOT NULL DEFAULT '',
    new_content TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'rolled_back')),
    baseline_pass_pow_k DOUBLE PRECISION NOT NULL DEFAULT 0,
    promoted_pass_pow_k DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    rolled_back_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_rsi_revisions_ws_status
    ON rsi_artifact_revisions (workspace_id, status, created_at DESC);

-- 6. Allow scheduled autonomous RSI evolution cycles in automation_rules
ALTER TABLE automation_rules
    DROP CONSTRAINT IF EXISTS automation_rules_trigger_kind_check;

ALTER TABLE automation_rules
    ADD CONSTRAINT automation_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'ticket_sla_warn',
        'idle_conversation_close',
        'eval_daily_regression',
        'shipping_anomaly_notify',
        'event_rule',
        'rsi_evolution_cycle'
    ));
