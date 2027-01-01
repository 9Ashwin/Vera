ALTER TABLE eval_runs
    DROP COLUMN IF EXISTS prompt_sha256,
    DROP COLUMN IF EXISTS recommendation_sha256;
