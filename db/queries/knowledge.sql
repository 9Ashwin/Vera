-- name: UpsertKnowledgeDoc :one
INSERT INTO knowledge_docs (workspace_id, title, slug, content, source)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id, slug) DO UPDATE
SET title = EXCLUDED.title, content = EXCLUDED.content, source = EXCLUDED.source, updated_at = NOW()
RETURNING id, workspace_id, title, slug, content, source, created_at, updated_at;

-- name: GetKnowledgeDocByID :one
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at
FROM knowledge_docs
WHERE id = $1 AND workspace_id = $2;

-- name: ListKnowledgeDocsByWorkspace :many
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at
FROM knowledge_docs
WHERE workspace_id = $1
ORDER BY updated_at DESC;

-- name: DeleteKnowledgeDoc :execrows
DELETE FROM knowledge_docs
WHERE id = $1 AND workspace_id = $2;

-- name: DeleteChunksByDocID :exec
DELETE FROM knowledge_chunks
WHERE doc_id = $1;

-- name: InsertKnowledgeChunk :one
INSERT INTO knowledge_chunks (workspace_id, doc_id, chunk_index, title, content)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (doc_id, chunk_index) DO UPDATE
SET title = EXCLUDED.title, content = EXCLUDED.content
RETURNING id, workspace_id, doc_id, chunk_index, title, content, created_at;
