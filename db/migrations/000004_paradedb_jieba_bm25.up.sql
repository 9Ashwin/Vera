DROP INDEX IF EXISTS idx_knowledge_chunks_bm25;

CREATE INDEX idx_knowledge_chunks_bm25 ON knowledge_chunks
    USING bm25 (id, workspace_id, (title::pdb.jieba), (content::pdb.jieba))
    WITH (key_field = 'id');
