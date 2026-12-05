-- name: UpsertKnowledgeDoc :one
INSERT INTO knowledge_docs (
    workspace_id, title, slug, content, source, category, file_type,
    doc_kind, similar_questions, expires_at,
    entity_aliases, applicable_scope, linked_tools, owner_name
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT (workspace_id, slug) DO UPDATE
SET title = EXCLUDED.title,
    content = EXCLUDED.content,
    source = EXCLUDED.source,
    category = EXCLUDED.category,
    file_type = EXCLUDED.file_type,
    doc_kind = EXCLUDED.doc_kind,
    similar_questions = EXCLUDED.similar_questions,
    expires_at = EXCLUDED.expires_at,
    entity_aliases = EXCLUDED.entity_aliases,
    applicable_scope = EXCLUDED.applicable_scope,
    linked_tools = EXCLUDED.linked_tools,
    owner_name = EXCLUDED.owner_name,
    version_no = knowledge_docs.version_no + 1,
    updated_at = NOW()
RETURNING id, workspace_id, title, slug, content, source, created_at, updated_at, category, file_type, doc_kind, similar_questions, hit_count, last_hit_at, expires_at, entity_aliases, applicable_scope, linked_tools, owner_name, version_no;

-- name: GetKnowledgeDocByID :one
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at, category, file_type, doc_kind, similar_questions, hit_count, last_hit_at, expires_at, entity_aliases, applicable_scope, linked_tools, owner_name, version_no
FROM knowledge_docs
WHERE id = $1 AND workspace_id = $2;

-- name: GetKnowledgeDocBySlug :one
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at, category, file_type, doc_kind, similar_questions, hit_count, last_hit_at, expires_at, entity_aliases, applicable_scope, linked_tools, owner_name, version_no
FROM knowledge_docs
WHERE workspace_id = $1 AND slug = $2;

-- name: GetKnowledgeDocsByIDs :many
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at, category, file_type, doc_kind, similar_questions, hit_count, last_hit_at, expires_at, entity_aliases, applicable_scope, linked_tools, owner_name, version_no
FROM knowledge_docs
WHERE workspace_id = $1
  AND id = ANY($2::uuid[]);

-- name: ListKnowledgeDocsByWorkspace :many
SELECT id, workspace_id, title, slug, content, source, created_at, updated_at, category, file_type, doc_kind, similar_questions, hit_count, last_hit_at, expires_at, entity_aliases, applicable_scope, linked_tools, owner_name, version_no
FROM knowledge_docs
WHERE workspace_id = $1
ORDER BY updated_at DESC;

-- name: IncrementKnowledgeDocHits :exec
UPDATE knowledge_docs
SET hit_count = hit_count + 1,
    last_hit_at = NOW()
WHERE workspace_id = $1
  AND id = ANY($2::uuid[]);

-- name: DeleteKnowledgeDoc :execrows
DELETE FROM knowledge_docs
WHERE id = $1 AND workspace_id = $2;

-- name: DeleteChunksByDocID :exec
DELETE FROM knowledge_chunks
WHERE doc_id = $1;

-- name: InsertKnowledgeChunk :one
INSERT INTO knowledge_chunks (workspace_id, doc_id, chunk_index, title, content, embedding)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (doc_id, chunk_index) DO UPDATE
SET title = EXCLUDED.title, content = EXCLUDED.content, embedding = EXCLUDED.embedding
RETURNING id, workspace_id, doc_id, chunk_index, title, content, created_at;

-- name: ListChunksByDocID :many
SELECT id, workspace_id, doc_id, chunk_index, title, content, created_at
FROM knowledge_chunks
WHERE doc_id = $1 AND workspace_id = $2
ORDER BY chunk_index ASC;

-- name: UpdateKnowledgeChunkContent :one
UPDATE knowledge_chunks
SET content = $3, embedding = $4
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, doc_id, chunk_index, title, content, created_at;

-- name: InsertKnowledgeDocRevision :one
INSERT INTO knowledge_doc_revisions (workspace_id, doc_id, title, category, content, saved_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, doc_id, title, category, content, saved_by, created_at;

-- name: ListKnowledgeDocRevisions :many
SELECT id, workspace_id, doc_id, title, category, content, saved_by, created_at
FROM knowledge_doc_revisions
WHERE doc_id = $1 AND workspace_id = $2
ORDER BY created_at DESC
LIMIT 20;

-- name: GetKnowledgeDocRevision :one
SELECT id, workspace_id, doc_id, title, category, content, saved_by, created_at
FROM knowledge_doc_revisions
WHERE id = $1 AND workspace_id = $2;

-- name: SearchKnowledgeChunksVector :many
SELECT c.id, c.doc_id, c.chunk_index, c.title, d.slug, d.category, d.doc_kind, d.applicable_scope, d.linked_tools, d.version_no, c.content, (1 - (c.embedding <=> $2))::float8 AS sim
FROM knowledge_chunks c
JOIN knowledge_docs d ON d.id = c.doc_id
WHERE c.workspace_id = $1
  AND c.embedding IS NOT NULL
  AND (d.expires_at IS NULL OR d.expires_at > NOW())
ORDER BY c.embedding <=> $2 ASC
LIMIT $3;

-- name: SearchKnowledgeChunksVectorScoped :many
SELECT c.id, c.doc_id, c.chunk_index, c.title, d.slug, d.category, d.doc_kind, d.applicable_scope, d.linked_tools, d.version_no, c.content, (1 - (c.embedding <=> $2))::float8 AS sim
FROM knowledge_chunks c
JOIN knowledge_docs d ON d.id = c.doc_id
WHERE c.workspace_id = $1
  AND c.embedding IS NOT NULL
  AND (d.expires_at IS NULL OR d.expires_at > NOW())
  AND (COALESCE(array_length($4::text[], 1), 0) = 0 OR d.category = ANY($4::text[]))
ORDER BY c.embedding <=> $2 ASC
LIMIT $3;

-- name: ListKnowledgeChunksForFallback :many
SELECT c.id, c.doc_id, c.chunk_index, c.title, d.slug, d.category, d.doc_kind, d.applicable_scope, d.linked_tools, d.version_no, c.content
FROM knowledge_chunks c
JOIN knowledge_docs d ON d.id = c.doc_id
WHERE c.workspace_id = $1
  AND (d.expires_at IS NULL OR d.expires_at > NOW());

-- name: ListAdjacentKnowledgeChunks :many
SELECT id, workspace_id, doc_id, chunk_index, title, content, created_at
FROM knowledge_chunks
WHERE doc_id = $1
  AND workspace_id = $2
  AND chunk_index >= $3
  AND chunk_index <= $4
ORDER BY chunk_index ASC;
