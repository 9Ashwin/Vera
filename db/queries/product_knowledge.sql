-- name: DeleteProductKnowledgeChunksByWorkspaceSKU :exec
DELETE FROM product_knowledge_chunks
WHERE workspace_id = $1 AND sku = $2;

-- name: InsertProductKnowledgeChunk :exec
INSERT INTO product_knowledge_chunks (
    workspace_id, sku, title, slug, chunk_index, content, embedding
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (workspace_id, sku, chunk_index) DO UPDATE
SET title = EXCLUDED.title,
    slug = EXCLUDED.slug,
    content = EXCLUDED.content,
    embedding = EXCLUDED.embedding,
    updated_at = NOW();

-- name: ListProductKnowledgeChunksByWorkspace :many
SELECT id, workspace_id, sku, title, slug, chunk_index, content
FROM product_knowledge_chunks
WHERE workspace_id = $1
ORDER BY sku ASC, chunk_index ASC;

-- name: SearchProductKnowledgeChunksVector :many
SELECT id, sku, title, slug, chunk_index, content,
       (1 - (embedding <=> $2))::float8 AS sim
FROM product_knowledge_chunks
WHERE workspace_id = $1
  AND embedding IS NOT NULL
  AND sku = ANY($3::text[])
ORDER BY embedding <=> $2 ASC
LIMIT $4;
