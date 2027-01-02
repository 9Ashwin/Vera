DROP TABLE IF EXISTS prompt_ab_assignments;
DROP TABLE IF EXISTS judge_investigations;

UPDATE prompt_experiments
SET status = 'validated'
WHERE status = 'experiment_running';

ALTER TABLE prompt_experiments
    DROP CONSTRAINT IF EXISTS prompt_experiments_status_check;

ALTER TABLE prompt_experiments
    ADD CONSTRAINT prompt_experiments_status_check
    CHECK (status IN ('draft', 'validated', 'approved', 'promoted', 'rejected', 'rolled_back'));

UPDATE agent_profiles
SET allowed_tools = COALESCE(
    (
        SELECT jsonb_agg(tool_name)
        FROM jsonb_array_elements_text(allowed_tools) AS tool_name
        WHERE tool_name <> 'recall_conversation_detail'
    ),
    '[]'::jsonb
)
WHERE jsonb_typeof(allowed_tools) = 'array';
