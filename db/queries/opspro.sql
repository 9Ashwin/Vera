-- name: SeedSkillGroup :exec
INSERT INTO skill_groups (workspace_id, slug, name, description, priority_weight, auto_route_keywords)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, slug) DO NOTHING;

-- name: ListSkillGroups :many
SELECT id, slug, name, description, priority_weight, auto_route_keywords, default_wecom_userid, default_feishu_open_id
FROM skill_groups
WHERE workspace_id = $1
ORDER BY priority_weight DESC, slug ASC;

-- name: GetSkillGroupBySlug :one
SELECT id, slug, name, description, priority_weight, auto_route_keywords, default_wecom_userid, default_feishu_open_id
FROM skill_groups
WHERE workspace_id = $1 AND slug = $2;

-- name: UpsertSkillGroup :one
INSERT INTO skill_groups (
    workspace_id, slug, name, description, priority_weight, auto_route_keywords,
    default_wecom_userid, default_feishu_open_id
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (workspace_id, slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    priority_weight = EXCLUDED.priority_weight,
    auto_route_keywords = EXCLUDED.auto_route_keywords,
    default_wecom_userid = EXCLUDED.default_wecom_userid,
    default_feishu_open_id = EXCLUDED.default_feishu_open_id
RETURNING id, slug, name, description, priority_weight, auto_route_keywords, default_wecom_userid, default_feishu_open_id;

-- name: GetSkillGroupName :one
SELECT name
FROM skill_groups
WHERE workspace_id = $1 AND slug = $2;

-- name: GetConversationVisitorExternalID :one
SELECT COALESCE(v.external_id, '')::text AS external_id
FROM conversations c
LEFT JOIN visitors v ON v.id = c.visitor_id
WHERE c.id = $1 AND c.workspace_id = $2;

-- name: SetConversationSkillGroup :execrows
UPDATE conversations
SET skill_group_slug = $1, updated_at = now()
WHERE id = $2 AND workspace_id = $3;

-- name: GetConversationQueueRow :one
SELECT status, COALESCE(skill_group_slug, 'general')::text AS skill_group_slug, assigned_operator_id, updated_at
FROM conversations
WHERE id = $1 AND workspace_id = $2;

-- name: CountOnlineOperators :one
SELECT COUNT(*)
FROM operators
WHERE workspace_id = $1 AND status = 'online';

-- name: CountQueuedConversationsAhead :one
SELECT COUNT(*)
FROM conversations
WHERE workspace_id = $1
  AND status = 'human_handling'
  AND assigned_operator_id IS NULL
  AND id <> $2
  AND updated_at <= $3;

-- name: GetLatestVisitorMessageContent :one
SELECT content
FROM messages
WHERE workspace_id = $1 AND conversation_id = $2 AND role = 'visitor'
ORDER BY created_at DESC
LIMIT 1;

-- name: GetTicketIDByUniqueKey :one
SELECT id
FROM tickets
WHERE workspace_id = $1 AND unique_key = $2;

-- name: ListMessagesForQA :many
SELECT role, content, COALESCE(metadata, '{}'::jsonb) AS metadata
FROM messages
WHERE workspace_id = $1 AND conversation_id = $2
ORDER BY created_at ASC;

-- name: CountApprovalsForConversation :one
SELECT COUNT(*)
FROM approvals
WHERE workspace_id = $1 AND conversation_id = $2;

-- name: CountHandoffsForConversation :one
SELECT COUNT(*)
FROM handoff_packages
WHERE workspace_id = $1 AND conversation_id = $2;

-- name: CountToolExecutionsForConversation :one
SELECT COUNT(*)
FROM tool_executions
WHERE workspace_id = $1 AND conversation_id = $2;

-- name: UpsertQAReport :one
INSERT INTO conversation_qa_reports (
    workspace_id, conversation_id, overall_score, policy_score, safety_score,
    etiquette_score, resolution_score, promise_fulfilled, risk_flags,
    summary, coaching_tip, reviewer_status, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now())
ON CONFLICT (workspace_id, conversation_id) DO UPDATE SET
    overall_score = EXCLUDED.overall_score,
    policy_score = EXCLUDED.policy_score,
    safety_score = EXCLUDED.safety_score,
    etiquette_score = EXCLUDED.etiquette_score,
    resolution_score = EXCLUDED.resolution_score,
    promise_fulfilled = EXCLUDED.promise_fulfilled,
    risk_flags = EXCLUDED.risk_flags,
    summary = EXCLUDED.summary,
    coaching_tip = EXCLUDED.coaching_tip,
    reviewer_status = EXCLUDED.reviewer_status,
    updated_at = now()
RETURNING id, created_at;

-- name: GetConversationVisitorDisplayName :one
SELECT COALESCE(v.display_name, v.external_id, 'Visitor')::text AS visitor_name
FROM conversations c
LEFT JOIN visitors v ON v.id = c.visitor_id
WHERE c.id = $1;

-- name: ListUninspectedResolvedConversations :many
SELECT c.id
FROM conversations c
LEFT JOIN conversation_qa_reports q ON q.conversation_id = c.id AND q.workspace_id = c.workspace_id
WHERE c.workspace_id = $1 AND c.status = 'resolved' AND q.id IS NULL
ORDER BY c.updated_at DESC
LIMIT 10;

-- name: ListQAReports :many
SELECT q.id, q.conversation_id, COALESCE(v.display_name, v.external_id, 'Visitor')::text AS visitor_name,
       q.overall_score, q.policy_score, q.safety_score, q.etiquette_score,
       q.resolution_score, q.promise_fulfilled, q.risk_flags,
       q.summary, q.coaching_tip, q.reviewer_status, q.created_at
FROM conversation_qa_reports q
LEFT JOIN conversations c ON c.id = q.conversation_id
LEFT JOIN visitors v ON v.id = c.visitor_id
WHERE q.workspace_id = $1
  AND ($2::text = '' OR q.reviewer_status = $2)
ORDER BY q.updated_at DESC
LIMIT 50;

-- name: GetQASummaryStats :one
SELECT
    COUNT(*)::bigint AS total_count,
    COALESCE(AVG(overall_score), 0)::float8 AS avg_score,
    COUNT(*) FILTER (WHERE overall_score >= 80)::bigint AS passed_count,
    COUNT(*) FILTER (WHERE reviewer_status = 'flagged')::bigint AS flagged_count,
    COUNT(*) FILTER (WHERE promise_fulfilled = TRUE)::bigint AS fulfilled_count
FROM conversation_qa_reports
WHERE workspace_id = $1;

-- name: MarkQAReportReviewed :execrows
UPDATE conversation_qa_reports
SET reviewer_status = 'reviewed', updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: SyncKnowledgeMiningFromThumbsDown :exec
INSERT INTO knowledge_mining_items (workspace_id, conversation_id, question, source_kind, sample_reply, ask_count)
SELECT
    f.workspace_id,
    f.conversation_id,
    COALESCE(
        (SELECT m.content FROM messages m
         WHERE m.conversation_id = f.conversation_id AND m.role = 'visitor' AND m.created_at <= msg.created_at
         ORDER BY m.created_at DESC LIMIT 1),
        NULLIF(f.reason, ''),
        'Pending visitor question'
    ) AS question,
    'thumbs_down',
    COALESCE(msg.content, ''),
    1
FROM message_feedback f
JOIN messages msg ON msg.id = f.message_id
WHERE f.workspace_id = $1 AND f.rating = 'down'
ON CONFLICT (workspace_id, question) DO NOTHING;

-- name: SyncKnowledgeMiningFromHandoffs :exec
INSERT INTO knowledge_mining_items (workspace_id, conversation_id, question, source_kind, sample_reply, ask_count)
SELECT DISTINCT ON (vq.q_text)
    h.workspace_id,
    h.conversation_id,
    vq.q_text,
    'handoff_gap',
    COALESCE(h.suggested_next_step, ''),
    1
FROM handoff_packages h
CROSS JOIN LATERAL (
    SELECT m.content AS q_text FROM messages m
    WHERE m.conversation_id = h.conversation_id AND m.role = 'visitor'
    ORDER BY m.created_at DESC LIMIT 1
) vq
WHERE h.workspace_id = $1 AND length(trim(vq.q_text)) >= 4
ON CONFLICT (workspace_id, question) DO NOTHING;

-- name: ListKnowledgeMiningItems :many
SELECT id, conversation_id, question, source_kind, sample_reply, ask_count, status, adopted_doc_id, review_note, reviewed_by, updated_at
FROM knowledge_mining_items
WHERE workspace_id = $1
  AND ($2::text = '' OR status = $2)
ORDER BY CASE status WHEN 'pending' THEN 0 WHEN 'adopted' THEN 1 ELSE 2 END, ask_count DESC, updated_at DESC
LIMIT 50;

-- name: GetKnowledgeMiningQuestion :one
SELECT question
FROM knowledge_mining_items
WHERE id = $1 AND workspace_id = $2;

-- name: MarkKnowledgeMiningAdopted :exec
UPDATE knowledge_mining_items
SET status = 'adopted', adopted_doc_id = $1, review_note = $4, reviewed_by = $5, updated_at = now()
WHERE id = $2 AND workspace_id = $3;

-- name: MarkKnowledgeMiningIgnored :execrows
UPDATE knowledge_mining_items
SET status = 'ignored', review_note = $3, reviewed_by = $4, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: ListAPIToolGroups :many
SELECT id, name, base_url, auth_kind, auth_header, (auth_secret <> '')::boolean AS has_secret, description, tools, enabled, updated_at
FROM api_tool_groups
WHERE workspace_id = $1
ORDER BY created_at DESC;

-- name: UpdateAPIToolGroup :one
UPDATE api_tool_groups
SET name = $1, base_url = $2, auth_kind = $3, auth_header = $4,
    auth_secret = CASE WHEN $5::text <> '' THEN $5 ELSE auth_secret END,
    description = $6, tools = $7, enabled = $8, updated_at = now()
WHERE id = $9 AND workspace_id = $10
RETURNING id, (auth_secret <> '')::boolean AS has_secret, updated_at;

-- name: CreateAPIToolGroup :one
INSERT INTO api_tool_groups (workspace_id, name, base_url, auth_kind, auth_header, auth_secret, description, tools, enabled)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
RETURNING id, (auth_secret <> '')::boolean AS has_secret, updated_at;

-- name: DeleteAPIToolGroup :execrows
DELETE FROM api_tool_groups
WHERE id = $1 AND workspace_id = $2;

-- name: GetAPIToolGroupAuth :one
SELECT base_url, auth_kind, auth_header, auth_secret
FROM api_tool_groups
WHERE id = $1 AND workspace_id = $2;
