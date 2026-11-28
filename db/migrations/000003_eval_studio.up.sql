CREATE TABLE eval_datasets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    version TEXT NOT NULL DEFAULT 'v1',
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, name, version)
);

CREATE TABLE eval_cases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    dataset_id UUID NOT NULL REFERENCES eval_datasets(id) ON DELETE CASCADE,
    case_key TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'policy_rag'
        CHECK (category IN ('policy_rag', 'order_lookup', 'approval_boundary', 'refusal_anti_hallucination', 'prompt_injection', 'badcase_regression')),
    buyer_external_id TEXT NOT NULL DEFAULT 'buyer-alice',
    input_message TEXT NOT NULL,
    reference_answer TEXT NOT NULL DEFAULT '',
    expected_tools TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    forbidden_tools TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    must_contain TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    must_not_contain TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    require_citations BOOLEAN NOT NULL DEFAULT FALSE,
    is_critical_gate BOOLEAN NOT NULL DEFAULT FALSE,
    source_feedback_id UUID REFERENCES message_feedback(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (dataset_id, case_key)
);
CREATE INDEX idx_eval_cases_dataset ON eval_cases (dataset_id, created_at ASC);

CREATE TABLE eval_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    dataset_id UUID NOT NULL REFERENCES eval_datasets(id) ON DELETE CASCADE,
    candidate_name TEXT NOT NULL,
    model_slot TEXT NOT NULL DEFAULT 'primary',
    model_name TEXT NOT NULL DEFAULT '',
    prompt_override TEXT NOT NULL DEFAULT '',
    judge_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    status TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'completed', 'failed')),
    total_cases INT NOT NULL DEFAULT 0,
    completed_cases INT NOT NULL DEFAULT 0,
    passed_cases INT NOT NULL DEFAULT 0,
    critical_failures INT NOT NULL DEFAULT 0,
    avg_score DOUBLE PRECISION NOT NULL DEFAULT 0,
    avg_latency_ms BIGINT NOT NULL DEFAULT 0,
    total_tokens INT NOT NULL DEFAULT 0,
    decision TEXT NOT NULL DEFAULT 'PENDING' CHECK (decision IN ('PENDING', 'PROMOTE', 'RETEST', 'REJECT')),
    created_by UUID REFERENCES operators(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);
CREATE INDEX idx_eval_runs_workspace_created ON eval_runs (workspace_id, created_at DESC);

CREATE TABLE eval_case_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id UUID NOT NULL REFERENCES eval_runs(id) ON DELETE CASCADE,
    case_id UUID NOT NULL REFERENCES eval_cases(id) ON DELETE CASCADE,
    case_key TEXT NOT NULL,
    category TEXT NOT NULL,
    input_message TEXT NOT NULL,
    actual_response TEXT NOT NULL DEFAULT '',
    tools_called TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    citations JSONB NOT NULL DEFAULT '[]'::JSONB,
    score DOUBLE PRECISION NOT NULL DEFAULT 0,
    passed BOOLEAN NOT NULL DEFAULT FALSE,
    critical_failure BOOLEAN NOT NULL DEFAULT FALSE,
    failure_reasons TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    rubric_scores JSONB NOT NULL DEFAULT '{}'::JSONB,
    judge_reason TEXT NOT NULL DEFAULT '',
    latency_ms BIGINT NOT NULL DEFAULT 0,
    total_tokens INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_eval_case_results_run ON eval_case_results (run_id, created_at ASC);
