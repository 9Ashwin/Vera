package memory

import (
	"context"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// memoryRow normalizes all scalar visitor_memories query rows into a single struct
// without scanning nullable pgvector columns.
type memoryRow struct {
	ID           pgtype.UUID        `json:"id"`
	WorkspaceID  pgtype.UUID        `json:"workspace_id"`
	VisitorID    pgtype.UUID        `json:"visitor_id"`
	Category     string             `json:"category"`
	Content      string             `json:"content"`
	Source       string             `json:"source"`
	Confidence   float64            `json:"confidence"`
	CreatedAt    pgtype.Timestamptz `json:"created_at"`
	UpdatedAt    pgtype.Timestamptz `json:"updated_at"`
	MemoryKey    string             `json:"memory_key"`
	Tier         string             `json:"tier"`
	ExpiresAt    pgtype.Timestamptz `json:"expires_at"`
	Status       string             `json:"status"`
	SupersededBy pgtype.UUID        `json:"superseded_by"`
	Generation   int32              `json:"generation"`
}

type sqlcMemoryRow interface {
	sqlc.ListVisitorMemoriesRow |
		sqlc.ListVisitorMemoriesByStatusRow |
		sqlc.GetVisitorMemoryByIDRow |
		sqlc.GetActiveVisitorMemoryByKeyRow |
		sqlc.CreateVisitorMemoryRow |
		sqlc.UpdateVisitorMemoryContentRow |
		sqlc.PromotePendingVisitorMemoryRow
}

func mapMemoryRows[T sqlcMemoryRow](rows []T) []memoryRow {
	out := make([]memoryRow, len(rows))
	for i, r := range rows {
		out[i] = memoryRow(r)
	}
	return out
}

type memoryJobFlusher interface {
	FlushMemoryExtractionJob(ctx context.Context, arg sqlc.FlushMemoryExtractionJobParams) error
}

type sqlcMemoryStore struct {
	*sqlc.Queries
}

var _ memoryStore = sqlcMemoryStore{}

func (s sqlcMemoryStore) ListVisitorMemories(ctx context.Context, arg sqlc.ListVisitorMemoriesParams) ([]memoryRow, error) {
	rows, err := s.Queries.ListVisitorMemories(ctx, arg)
	if err != nil {
		return nil, err
	}
	return mapMemoryRows(rows), nil
}

func (s sqlcMemoryStore) ListVisitorMemoriesByStatus(ctx context.Context, arg sqlc.ListVisitorMemoriesByStatusParams) ([]memoryRow, error) {
	rows, err := s.Queries.ListVisitorMemoriesByStatus(ctx, arg)
	if err != nil {
		return nil, err
	}
	return mapMemoryRows(rows), nil
}

func (s sqlcMemoryStore) GetVisitorMemoryByID(ctx context.Context, arg sqlc.GetVisitorMemoryByIDParams) (memoryRow, error) {
	row, err := s.Queries.GetVisitorMemoryByID(ctx, arg)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRow(row), nil
}

func (s sqlcMemoryStore) GetActiveVisitorMemoryByKey(ctx context.Context, arg sqlc.GetActiveVisitorMemoryByKeyParams) (memoryRow, error) {
	row, err := s.Queries.GetActiveVisitorMemoryByKey(ctx, arg)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRow(row), nil
}

func (s sqlcMemoryStore) CreateVisitorMemory(ctx context.Context, arg sqlc.CreateVisitorMemoryParams) (memoryRow, error) {
	row, err := s.Queries.CreateVisitorMemory(ctx, arg)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRow(row), nil
}

func (s sqlcMemoryStore) UpdateVisitorMemoryContent(ctx context.Context, arg sqlc.UpdateVisitorMemoryContentParams) (memoryRow, error) {
	row, err := s.Queries.UpdateVisitorMemoryContent(ctx, arg)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRow(row), nil
}

func (s sqlcMemoryStore) PromotePendingVisitorMemory(ctx context.Context, arg sqlc.PromotePendingVisitorMemoryParams) (memoryRow, error) {
	row, err := s.Queries.PromotePendingVisitorMemory(ctx, arg)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRow(row), nil
}
