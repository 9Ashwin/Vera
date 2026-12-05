DROP INDEX IF EXISTS idx_knowledge_docs_workspace_kind_version;

ALTER TABLE knowledge_mining_items
    DROP COLUMN IF EXISTS reviewed_by,
    DROP COLUMN IF EXISTS review_note;

UPDATE knowledge_docs
SET doc_kind = 'document'
WHERE doc_kind = 'rule';

ALTER TABLE knowledge_docs
    DROP CONSTRAINT IF EXISTS knowledge_docs_doc_kind_check,
    ADD CONSTRAINT knowledge_docs_doc_kind_check
        CHECK (doc_kind IN ('document', 'faq')),
    DROP COLUMN IF EXISTS version_no,
    DROP COLUMN IF EXISTS owner_name,
    DROP COLUMN IF EXISTS linked_tools,
    DROP COLUMN IF EXISTS applicable_scope,
    DROP COLUMN IF EXISTS entity_aliases;
