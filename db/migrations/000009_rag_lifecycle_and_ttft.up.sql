ALTER TABLE knowledge_docs
    ADD COLUMN IF NOT EXISTS doc_kind text NOT NULL DEFAULT 'document'
        CHECK (doc_kind IN ('document', 'faq')),
    ADD COLUMN IF NOT EXISTS similar_questions jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS hit_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_hit_at timestamptz,
    ADD COLUMN IF NOT EXISTS expires_at timestamptz;

CREATE INDEX IF NOT EXISTS idx_knowledge_docs_workspace_kind_expires
    ON knowledge_docs (workspace_id, doc_kind, expires_at);

ALTER TABLE agent_runs
    ADD COLUMN IF NOT EXISTS ttft_ms bigint NOT NULL DEFAULT 0;
