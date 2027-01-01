-- Dedicated product-detail knowledge storage. Keeping product chunks out of the generic
-- knowledge_docs/knowledge_chunks tables prevents product content from skewing global BM25
-- corpus statistics/IDF and from leaking into policy-only citations.
CREATE TABLE IF NOT EXISTS product_knowledge_chunks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    sku TEXT NOT NULL,
    title TEXT NOT NULL,
    slug TEXT NOT NULL,
    chunk_index INT NOT NULL,
    content TEXT NOT NULL,
    embedding vector(1536),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, sku, chunk_index)
);

CREATE INDEX IF NOT EXISTS idx_product_knowledge_chunks_workspace_sku
    ON product_knowledge_chunks (workspace_id, sku);

CREATE INDEX IF NOT EXISTS idx_product_knowledge_chunks_bm25
    ON product_knowledge_chunks
    USING bm25 (id, workspace_id, title, content)
    WITH (key_field = 'id');

CREATE INDEX IF NOT EXISTS idx_product_knowledge_chunks_embedding
    ON product_knowledge_chunks
    USING hnsw (embedding vector_cosine_ops);

-- Remove product-detail documents that earlier builds seeded into the generic KB tables.
DELETE FROM knowledge_docs
WHERE source = 'seed'
  AND (slug LIKE 'product-sku-%' OR slug LIKE 'en-product-sku-%');
