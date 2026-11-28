ALTER TABLE agent_runs
    DROP COLUMN IF EXISTS ttft_ms;

DROP INDEX IF EXISTS idx_knowledge_docs_workspace_kind_expires;

ALTER TABLE knowledge_docs
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS last_hit_at,
    DROP COLUMN IF EXISTS hit_count,
    DROP COLUMN IF EXISTS similar_questions,
    DROP COLUMN IF EXISTS doc_kind;
