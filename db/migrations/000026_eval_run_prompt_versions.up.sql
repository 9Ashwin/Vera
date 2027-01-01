-- 1. Record the effective prompt revision hashes for every evaluation run.
ALTER TABLE eval_runs
    ADD COLUMN IF NOT EXISTS prompt_sha256 TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS recommendation_sha256 TEXT NOT NULL DEFAULT '';
