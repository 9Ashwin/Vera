DELETE FROM automation_rules WHERE trigger_kind = 'rsi_evolution_cycle';

ALTER TABLE automation_rules
    DROP CONSTRAINT IF EXISTS automation_rules_trigger_kind_check;

ALTER TABLE automation_rules
    ADD CONSTRAINT automation_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'ticket_sla_warn',
        'idle_conversation_close',
        'eval_daily_regression',
        'shipping_anomaly_notify',
        'event_rule'
    ));

DROP INDEX IF EXISTS idx_rsi_revisions_ws_status;
DROP TABLE IF EXISTS rsi_artifact_revisions;

DROP INDEX IF EXISTS idx_rsi_cycles_ws_created;
DROP TABLE IF EXISTS rsi_cycles;

ALTER TABLE eval_case_results
    DROP COLUMN IF EXISTS atomic_checks,
    DROP COLUMN IF EXISTS tool_sequence,
    DROP COLUMN IF EXISTS trials_passed,
    DROP COLUMN IF EXISTS trials_run,
    DROP COLUMN IF EXISTS split;

ALTER TABLE eval_runs
    DROP COLUMN IF EXISTS skill_overrides,
    DROP COLUMN IF EXISTS redundant_tool_calls,
    DROP COLUMN IF EXISTS avg_tool_calls,
    DROP COLUMN IF EXISTS challenge_pass_rate,
    DROP COLUMN IF EXISTS holdout_pass_rate,
    DROP COLUMN IF EXISTS splits,
    DROP COLUMN IF EXISTS pass_pow_k,
    DROP COLUMN IF EXISTS pass_at_k,
    DROP COLUMN IF EXISTS trials;

DROP INDEX IF EXISTS idx_eval_cases_dataset_split;
ALTER TABLE eval_cases
    DROP COLUMN IF EXISTS fact_grounding_enabled,
    DROP COLUMN IF EXISTS rubric_checks,
    DROP COLUMN IF EXISTS tool_calls_dag,
    DROP COLUMN IF EXISTS split;
