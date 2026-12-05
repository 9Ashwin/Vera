DO $$
DECLARE
    r RECORD;
BEGIN
    FOR r IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'knowledge_docs'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) ILIKE '%doc_kind%'
    LOOP
        EXECUTE format('ALTER TABLE knowledge_docs DROP CONSTRAINT IF EXISTS %I', r.conname);
    END LOOP;
END $$;

UPDATE knowledge_docs
SET doc_kind = 'document'
WHERE doc_kind NOT IN ('rule', 'document', 'faq');

ALTER TABLE knowledge_docs
    ADD CONSTRAINT knowledge_docs_doc_kind_check
        CHECK (doc_kind IN ('rule', 'document', 'faq')),
    ADD COLUMN IF NOT EXISTS entity_aliases jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS applicable_scope text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS linked_tools jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS owner_name text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS version_no integer NOT NULL DEFAULT 1;

CREATE INDEX IF NOT EXISTS idx_knowledge_docs_workspace_kind_version
    ON knowledge_docs (workspace_id, doc_kind, version_no DESC);

ALTER TABLE knowledge_mining_items
    ADD COLUMN IF NOT EXISTS review_note text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reviewed_by text NOT NULL DEFAULT '';
