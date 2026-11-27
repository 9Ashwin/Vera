-- name: CreateTicket :one
INSERT INTO tickets (
    workspace_id, conversation_id, visitor_id, unique_key, title, description,
    category, priority, status, assignee_id, created_by_operator_id, sla_due_at, custom_fields
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- name: GetTicketByID :one
SELECT * FROM tickets
WHERE workspace_id = $1 AND id = $2
LIMIT 1;

-- name: GetTicketByUniqueKey :one
SELECT * FROM tickets
WHERE workspace_id = $1 AND unique_key = $2
LIMIT 1;

-- name: ListTickets :many
SELECT * FROM tickets
WHERE workspace_id = $1
  AND ($2::text = '' OR status = $2)
  AND ($3::text = '' OR priority = $3)
  AND ($4::uuid IS NULL OR assignee_id = $4)
  AND ($5::uuid IS NULL OR conversation_id = $5)
ORDER BY
  CASE priority
    WHEN 'critical' THEN 1
    WHEN 'urgent' THEN 2
    WHEN 'normal' THEN 3
    ELSE 4
  END ASC,
  created_at DESC
LIMIT $6;

-- name: ListTicketsByVisitor :many
SELECT * FROM tickets
WHERE workspace_id = $1 AND visitor_id = $2
ORDER BY created_at DESC
LIMIT $3;

-- name: ClaimTicketAtomic :one
UPDATE tickets
SET status = 'in_progress',
    assignee_id = $3,
    updated_at = NOW()
WHERE workspace_id = $1
  AND id = $2
  AND status IN ('submitted', 'open')
RETURNING *;

-- name: TransferTicket :one
UPDATE tickets
SET assignee_id = $3,
    status = CASE WHEN status IN ('submitted', 'open') THEN 'in_progress' ELSE status END,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2 AND status <> 'resolved'
RETURNING *;

-- name: UpdateTicketStatus :one
UPDATE tickets
SET status = $3,
    resolved_at = CASE WHEN $3 = 'resolved' THEN NOW() ELSE resolved_at END,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2
RETURNING *;

-- name: UrgeTicket :one
UPDATE tickets
SET urge_count = urge_count + 1,
    last_urged_at = NOW(),
    priority = CASE WHEN priority = 'low' THEN 'normal' WHEN priority = 'normal' THEN 'urgent' ELSE priority END,
    updated_at = NOW()
WHERE workspace_id = $1 AND id = $2 AND status <> 'resolved'
RETURNING *;

-- name: AppendTicketEvent :one
INSERT INTO ticket_events (workspace_id, ticket_id, actor_type, actor_id, event_type, body, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListTicketEvents :many
SELECT * FROM ticket_events
WHERE workspace_id = $1 AND ticket_id = $2
ORDER BY created_at ASC;

-- name: CountTicketStats :one
SELECT
    COUNT(*)::bigint AS total_tickets,
    COUNT(*) FILTER (WHERE status IN ('submitted', 'open'))::bigint AS open_tickets,
    COUNT(*) FILTER (WHERE status = 'in_progress')::bigint AS in_progress_tickets,
    COUNT(*) FILTER (WHERE status = 'resolved')::bigint AS resolved_tickets,
    COUNT(*) FILTER (WHERE status <> 'resolved' AND sla_due_at < NOW())::bigint AS sla_breached_tickets
FROM tickets
WHERE workspace_id = $1;
