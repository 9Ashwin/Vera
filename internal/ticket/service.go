package ticket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/9Ashwin/relaydesk/internal/realtime"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
)

const claimLockTTL = 10 * time.Second

// Valid ticket categories, priorities, and states.
var (
	validCategories = map[string]bool{
		"refund": true, "shipping": true, "invoice": true, "complaint": true, "general": true,
	}
	validPriorities = map[string]bool{
		"low": true, "normal": true, "urgent": true, "critical": true,
	}
	validStatuses = map[string]bool{
		"submitted": true, "open": true, "in_progress": true, "on_hold": true, "resolved": true,
	}
)

// CreateInput holds parameters for creating a tracked support Ticket.
type CreateInput struct {
	WorkspaceID         uuid.UUID
	ConversationID      *uuid.UUID
	VisitorID           *uuid.UUID
	UniqueKey           string
	Title               string
	Description         string
	Category            string
	Priority            string
	AssigneeID          *uuid.UUID
	CreatedByOperatorID *uuid.UUID
	CustomFields        map[string]any
}

// ListFilter filters workspace tickets.
type ListFilter struct {
	Status         string
	Priority       string
	AssigneeID     *uuid.UUID
	ConversationID *uuid.UUID
	Limit          int32
}

// Detail combines a Ticket record with its chronological timeline events.
type Detail struct {
	Ticket sqlc.Ticket        `json:"ticket"`
	Events []sqlc.TicketEvent `json:"events"`
}

// Service manages ticket lifecycle, idempotency, Redis-locked exclusive claiming, SLA, and timeline events.
type Service struct {
	queries *sqlc.Queries
	rdb     *redis.Client
	broker  *realtime.Broker
}

func NewService(queries *sqlc.Queries, rdb *redis.Client, broker *realtime.Broker) *Service {
	return &Service{
		queries: queries,
		rdb:     rdb,
		broker:  broker,
	}
}

func slaDurationForPriority(priority string) time.Duration {
	switch priority {
	case "critical":
		return 2 * time.Hour
	case "urgent":
		return 4 * time.Hour
	case "low":
		return 72 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// Create creates a new Ticket with strict unique_key idempotency (returns 409 Conflict on duplicates).
func (s *Service) Create(ctx context.Context, in CreateInput) (sqlc.Ticket, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return sqlc.Ticket{}, apperror.BadRequest("empty_title", "ticket title is required")
	}
	if len([]rune(in.Title)) > 120 {
		return sqlc.Ticket{}, apperror.BadRequest("title_too_long", "ticket title must be <= 120 characters")
	}
	if in.Category == "" {
		in.Category = "general"
	}
	if !validCategories[in.Category] {
		return sqlc.Ticket{}, apperror.BadRequest("invalid_category", "unsupported ticket category")
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	if !validPriorities[in.Priority] {
		return sqlc.Ticket{}, apperror.BadRequest("invalid_priority", "unsupported ticket priority")
	}

	status := "open"
	if in.AssigneeID != nil {
		status = "in_progress"
	}

	var uniqueKey pgtype.Text
	if trimmed := strings.TrimSpace(in.UniqueKey); trimmed != "" {
		uniqueKey = pgtype.Text{String: trimmed, Valid: true}
	}

	customJSON, _ := json.Marshal(in.CustomFields)
	if len(customJSON) == 0 || string(customJSON) == "null" {
		customJSON = []byte("{}")
	}

	slaDue := time.Now().Add(slaDurationForPriority(in.Priority))
	ticket, err := s.queries.CreateTicket(ctx, sqlc.CreateTicketParams{
		WorkspaceID:         toPGUUID(in.WorkspaceID),
		ConversationID:      toNullablePGUUID(in.ConversationID),
		VisitorID:           toNullablePGUUID(in.VisitorID),
		UniqueKey:           uniqueKey,
		Title:               in.Title,
		Description:         strings.TrimSpace(in.Description),
		Category:            in.Category,
		Priority:            in.Priority,
		Status:              status,
		AssigneeID:          toNullablePGUUID(in.AssigneeID),
		CreatedByOperatorID: toNullablePGUUID(in.CreatedByOperatorID),
		SlaDueAt:            pgtype.Timestamptz{Time: slaDue, Valid: true},
		CustomFields:        customJSON,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return sqlc.Ticket{}, apperror.Conflict("duplicate_ticket", "a ticket with this unique_key already exists")
		}
		return sqlc.Ticket{}, apperror.Internal("failed to create ticket", err)
	}

	actorType := "system"
	actorID := "system"
	if in.CreatedByOperatorID != nil {
		actorType = "operator"
		actorID = in.CreatedByOperatorID.String()
	}
	_, _ = s.appendEvent(ctx, in.WorkspaceID, uuid.UUID(ticket.ID.Bytes), actorType, actorID, "created",
		fmt.Sprintf("创建工单（优先级：%s，分类：%s）", ticket.Priority, ticket.Category),
		map[string]any{"priority": ticket.Priority, "category": ticket.Category})

	s.broadcast(ctx, in.WorkspaceID, ticket, "TICKET_CREATED")
	return ticket, nil
}

// List returns filtered workspace tickets ordered by priority and recency.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, filter ListFilter) ([]sqlc.Ticket, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.queries.ListTickets(ctx, sqlc.ListTicketsParams{
		WorkspaceID: toPGUUID(workspaceID),
		Column2:     filter.Status,
		Column3:     filter.Priority,
		Column4:     toNullablePGUUID(filter.AssigneeID),
		Column5:     toNullablePGUUID(filter.ConversationID),
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("failed to list tickets", err)
	}
	return rows, nil
}

// ListByVisitor returns tickets associated with a specific Visitor.
func (s *Service) ListByVisitor(ctx context.Context, workspaceID, visitorID uuid.UUID, limit int32) ([]sqlc.Ticket, error) {
	if limit <= 0 {
		limit = 20
	}
	return s.queries.ListTicketsByVisitor(ctx, sqlc.ListTicketsByVisitorParams{
		WorkspaceID: toPGUUID(workspaceID),
		VisitorID:   toNullablePGUUID(&visitorID),
		Limit:       limit,
	})
}

// GetWithEvents returns a ticket and its chronological event timeline.
func (s *Service) GetWithEvents(ctx context.Context, workspaceID, ticketID uuid.UUID) (Detail, error) {
	t, err := s.queries.GetTicketByID(ctx, sqlc.GetTicketByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Detail{}, apperror.NotFound("ticket_not_found", "ticket not found")
		}
		return Detail{}, apperror.Internal("failed to load ticket", err)
	}
	events, err := s.queries.ListTicketEvents(ctx, sqlc.ListTicketEventsParams{
		WorkspaceID: toPGUUID(workspaceID),
		TicketID:    toPGUUID(ticketID),
	})
	if err != nil {
		return Detail{}, apperror.Internal("failed to load ticket timeline", err)
	}
	return Detail{Ticket: t, Events: events}, nil
}

// Claim exclusively assigns an open/submitted ticket to operatorID using a Redis SETNX lock + atomic SQL transition.
func (s *Service) Claim(ctx context.Context, workspaceID, ticketID, operatorID uuid.UUID) (sqlc.Ticket, error) {
	lockKey := fmt.Sprintf("relaydesk:ticket:claim:%s", ticketID.String())
	if s.rdb != nil {
		acquired, err := s.rdb.SetNX(ctx, lockKey, operatorID.String(), claimLockTTL).Result()
		if err != nil {
			return sqlc.Ticket{}, apperror.Internal("failed to acquire claim lock", err)
		}
		if !acquired {
			return sqlc.Ticket{}, apperror.Conflict("ticket_claim_busy", "ticket is currently being claimed by another operator")
		}
		defer func() {
			_ = s.rdb.Del(context.Background(), lockKey).Err()
		}()
	}

	updated, err := s.queries.ClaimTicketAtomic(ctx, sqlc.ClaimTicketAtomicParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
		AssigneeID:  toPGUUID(operatorID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Ticket{}, apperror.Conflict("ticket_already_claimed", "ticket is not open or has already been claimed")
		}
		return sqlc.Ticket{}, apperror.Internal("failed to claim ticket", err)
	}

	_, _ = s.appendEvent(ctx, workspaceID, ticketID, "operator", operatorID.String(), "claimed",
		"坐席已申领工单，进入处理中状态", map[string]any{"assignee_id": operatorID.String()})
	s.broadcast(ctx, workspaceID, updated, "TICKET_UPDATED")
	return updated, nil
}

// Transfer reassigns an active ticket to another operator.
func (s *Service) Transfer(ctx context.Context, workspaceID, ticketID, actorID, targetOperatorID uuid.UUID, note string) (sqlc.Ticket, error) {
	updated, err := s.queries.TransferTicket(ctx, sqlc.TransferTicketParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
		AssigneeID:  toPGUUID(targetOperatorID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Ticket{}, apperror.Conflict("ticket_not_transferable", "ticket not found or already resolved")
		}
		return sqlc.Ticket{}, apperror.Internal("failed to transfer ticket", err)
	}

	body := strings.TrimSpace(note)
	if body == "" {
		body = "工单已转交其他坐席处理"
	}
	_, _ = s.appendEvent(ctx, workspaceID, ticketID, "operator", actorID.String(), "transferred", body,
		map[string]any{"target_operator_id": targetOperatorID.String()})
	s.broadcast(ctx, workspaceID, updated, "TICKET_UPDATED")
	return updated, nil
}

// Reply appends an operator progress note / reply to the ticket timeline.
func (s *Service) Reply(ctx context.Context, workspaceID, ticketID, operatorID uuid.UUID, body string) (sqlc.TicketEvent, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return sqlc.TicketEvent{}, apperror.BadRequest("empty_reply", "reply body is required")
	}
	if _, err := s.queries.GetTicketByID(ctx, sqlc.GetTicketByIDParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.TicketEvent{}, apperror.NotFound("ticket_not_found", "ticket not found")
		}
		return sqlc.TicketEvent{}, apperror.Internal("failed to verify ticket", err)
	}
	return s.appendEvent(ctx, workspaceID, ticketID, "operator", operatorID.String(), "replied", body, nil)
}

// UpdateStatus transitions a ticket to on_hold, in_progress, or resolved.
func (s *Service) UpdateStatus(ctx context.Context, workspaceID, ticketID, operatorID uuid.UUID, status, note string) (sqlc.Ticket, error) {
	if !validStatuses[status] {
		return sqlc.Ticket{}, apperror.BadRequest("invalid_status", "unsupported ticket status")
	}
	updated, err := s.queries.UpdateTicketStatus(ctx, sqlc.UpdateTicketStatusParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
		Status:      status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Ticket{}, apperror.NotFound("ticket_not_found", "ticket not found")
		}
		return sqlc.Ticket{}, apperror.Internal("failed to update ticket status", err)
	}

	evType := "status_changed"
	if status == "resolved" {
		evType = "resolved"
	}
	body := strings.TrimSpace(note)
	if body == "" {
		body = fmt.Sprintf("工单状态变更为 %s", status)
	}
	_, _ = s.appendEvent(ctx, workspaceID, ticketID, "operator", operatorID.String(), evType, body,
		map[string]any{"status": status})
	s.broadcast(ctx, workspaceID, updated, "TICKET_UPDATED")
	return updated, nil
}

// Urge increments urge_count, escalates priority, and logs an SLA urge event.
func (s *Service) Urge(ctx context.Context, workspaceID, ticketID uuid.UUID, actorType, actorID, note string) (sqlc.Ticket, error) {
	updated, err := s.queries.UrgeTicket(ctx, sqlc.UrgeTicketParams{
		WorkspaceID: toPGUUID(workspaceID),
		ID:          toPGUUID(ticketID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Ticket{}, apperror.Conflict("ticket_not_urgeable", "ticket not found or already resolved")
		}
		return sqlc.Ticket{}, apperror.Internal("failed to urge ticket", err)
	}

	body := strings.TrimSpace(note)
	if body == "" {
		body = fmt.Sprintf("触发第 %d 次催办，当前优先级：%s", updated.UrgeCount, updated.Priority)
	}
	_, _ = s.appendEvent(ctx, workspaceID, ticketID, actorType, actorID, "urged", body,
		map[string]any{"urge_count": updated.UrgeCount, "priority": updated.Priority})
	s.broadcast(ctx, workspaceID, updated, "TICKET_URGED")
	return updated, nil
}

// Stats returns aggregate workspace ticket counts for metrics dashboards.
func (s *Service) Stats(ctx context.Context, workspaceID uuid.UUID) (sqlc.CountTicketStatsRow, error) {
	return s.queries.CountTicketStats(ctx, toPGUUID(workspaceID))
}

func (s *Service) appendEvent(ctx context.Context, workspaceID, ticketID uuid.UUID, actorType, actorID, eventType, body string, meta map[string]any) (sqlc.TicketEvent, error) {
	metaJSON, _ := json.Marshal(meta)
	if len(metaJSON) == 0 || string(metaJSON) == "null" {
		metaJSON = []byte("{}")
	}
	return s.queries.AppendTicketEvent(ctx, sqlc.AppendTicketEventParams{
		WorkspaceID: toPGUUID(workspaceID),
		TicketID:    toPGUUID(ticketID),
		ActorType:   actorType,
		ActorID:     actorID,
		EventType:   eventType,
		Body:        body,
		Metadata:    metaJSON,
	})
}

func (s *Service) broadcast(ctx context.Context, workspaceID uuid.UUID, t sqlc.Ticket, eventType string) {
	if s.broker == nil {
		return
	}
	convID := ""
	if t.ConversationID.Valid {
		convID = uuid.UUID(t.ConversationID.Bytes).String()
	}
	_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{
		Type:           eventType,
		ConversationID: convID,
		Payload: map[string]any{
			"ticket_id": uuid.UUID(t.ID.Bytes).String(),
			"title":     t.Title,
			"status":    t.Status,
			"priority":  t.Priority,
		},
	})
}

func toPGUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func toNullablePGUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *id, Valid: true}
}
