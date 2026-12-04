package memory

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

const (
	TierStable    = "stable"
	TierEphemeral = "ephemeral"

	StatusActive     = "active"
	StatusPending    = "pending"
	StatusSuperseded = "superseded"
	StatusArchived   = "archived"

	CategoryProfile    = "profile"
	CategoryPreference = "preference"
	CategoryFact       = "fact"
	CategoryInvoice    = "invoice"
	CategoryRisk       = "risk"

	ModeOff       = "off"
	ModeRulesOnly = "rules_only"
	ModeAuto      = "auto"

	confidenceOperator = 1.0
	confidenceAuto     = 0.85
	confidenceInferred = 0.65
	minInjectConf      = 0.50

	defaultEphemeralTT = 7 * 24 * time.Hour
	suppressionTTL     = 30 * 24 * time.Hour
	maxMemoryRunes     = 300
	embedWriteTimeout  = 5 * time.Second
)

var (
	// ErrSensitiveContent indicates memory content consisted solely of redacted secrets.
	ErrSensitiveContent = apperror.BadRequest("sensitive_content", "记忆内容仅包含敏感凭据，已拒绝写入")
	// ErrMemoryDisabled indicates memory storage/recall is disabled for this workspace/visitor.
	ErrMemoryDisabled = apperror.BadRequest("memory_disabled", "当前客户记忆已停用")
	// ErrMemorySuppressed indicates content matches an operator deletion/rejection suppression entry.
	ErrMemorySuppressed = apperror.BadRequest("memory_suppressed", "该记忆已被坐席删除或拒绝，暂不重复写入")
)

type memoryStore interface {
	ListVisitorMemories(ctx context.Context, arg sqlc.ListVisitorMemoriesParams) ([]memoryRow, error)
	ListVisitorMemoriesByStatus(ctx context.Context, arg sqlc.ListVisitorMemoriesByStatusParams) ([]memoryRow, error)
	GetVisitorMemoryByID(ctx context.Context, arg sqlc.GetVisitorMemoryByIDParams) (memoryRow, error)
	GetActiveVisitorMemoryByKey(ctx context.Context, arg sqlc.GetActiveVisitorMemoryByKeyParams) (memoryRow, error)
	CreateVisitorMemory(ctx context.Context, arg sqlc.CreateVisitorMemoryParams) (memoryRow, error)
	UpdateVisitorMemoryContent(ctx context.Context, arg sqlc.UpdateVisitorMemoryContentParams) (memoryRow, error)
	PromotePendingVisitorMemory(ctx context.Context, arg sqlc.PromotePendingVisitorMemoryParams) (memoryRow, error)
	MarkVisitorMemorySuperseded(ctx context.Context, arg sqlc.MarkVisitorMemorySupersededParams) error
	MarkVisitorMemoryArchived(ctx context.Context, arg sqlc.MarkVisitorMemoryArchivedParams) (int64, error)
	DeleteVisitorMemory(ctx context.Context, arg sqlc.DeleteVisitorMemoryParams) (int64, error)
	DeleteVisitorMemoriesByVisitor(ctx context.Context, arg sqlc.DeleteVisitorMemoriesByVisitorParams) error
	SearchVisitorMemoriesVector(ctx context.Context, arg sqlc.SearchVisitorMemoriesVectorParams) ([]sqlc.SearchVisitorMemoriesVectorRow, error)
	GetVisitorMemoryState(ctx context.Context, arg sqlc.GetVisitorMemoryStateParams) (sqlc.VisitorMemoryState, error)
	UpsertVisitorMemoryState(ctx context.Context, arg sqlc.UpsertVisitorMemoryStateParams) (sqlc.VisitorMemoryState, error)
	TouchVisitorMemoryExtractedAt(ctx context.Context, arg sqlc.TouchVisitorMemoryExtractedAtParams) error
	BumpVisitorMemoryGeneration(ctx context.Context, arg sqlc.BumpVisitorMemoryGenerationParams) (sqlc.VisitorMemoryState, error)
	UpsertVisitorMemorySuppression(ctx context.Context, arg sqlc.UpsertVisitorMemorySuppressionParams) error
	HasActiveMemorySuppression(ctx context.Context, arg sqlc.HasActiveMemorySuppressionParams) (bool, error)
	DeleteVisitorMemorySuppressionsByVisitor(ctx context.Context, arg sqlc.DeleteVisitorMemorySuppressionsByVisitorParams) error
	EnqueueMemoryExtractionJob(ctx context.Context, arg sqlc.EnqueueMemoryExtractionJobParams) error
	ClaimDueMemoryExtractionJobs(ctx context.Context, limit int32) ([]sqlc.VisitorMemoryExtractionJob, error)
	CompleteMemoryExtractionJob(ctx context.Context, arg sqlc.CompleteMemoryExtractionJobParams) error
	FailMemoryExtractionJob(ctx context.Context, arg sqlc.FailMemoryExtractionJobParams) error
	ResetMemoryExtractionJobsForVisitor(ctx context.Context, arg sqlc.ResetMemoryExtractionJobsForVisitorParams) error
	GetConversationByID(ctx context.Context, arg sqlc.GetConversationByIDParams) (sqlc.Conversation, error)
	ListConversationMessagesSince(ctx context.Context, arg sqlc.ListConversationMessagesSinceParams) ([]sqlc.Message, error)
}

// TextEmbedder embeds normalized memory statements into 1536-dim vectors.
type TextEmbedder interface {
	Embed(ctx context.Context, text string) pgvector.Vector
}

// WorkspaceMemoryConfig holds workspace-scoped memory governance settings.
type WorkspaceMemoryConfig struct {
	Mode                string
	ExtractDelaySeconds int32
	VectorRecall        bool
	Instructions        string
}

// SettingsReader loads workspace-level memory configuration.
type SettingsReader func(ctx context.Context, workspaceID uuid.UUID) (WorkspaceMemoryConfig, error)

// AuditRecorder persists operator governance audit events (never copying memory content).
type AuditRecorder func(ctx context.Context, workspaceID uuid.UUID, actorType, actorID, action, targetType, targetID string, metadata map[string]any) error

// MemoryItem is the clean API representation of a governed visitor memory (omitting raw embeddings).
type MemoryItem struct {
	ID           string     `json:"id"`
	WorkspaceID  string     `json:"workspace_id"`
	VisitorID    string     `json:"visitor_id"`
	Category     string     `json:"category"`
	Content      string     `json:"content"`
	Source       string     `json:"source"`
	Confidence   float64    `json:"confidence"`
	MemoryKey    string     `json:"memory_key,omitempty"`
	Tier         string     `json:"tier"`
	Status       string     `json:"status"`
	SupersededBy string     `json:"superseded_by,omitempty"`
	Generation   int32      `json:"generation"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// MemoryBundle is returned to Desk Workbench with active memories, pending inferences, optional history, and switches.
type MemoryBundle struct {
	Memories             []MemoryItem `json:"memories"`
	Pending              []MemoryItem `json:"pending"`
	History              []MemoryItem `json:"history,omitempty"`
	VisitorMemoryEnabled bool         `json:"visitor_memory_enabled"`
	Generation           int32        `json:"generation"`
	WorkspaceMode        string       `json:"workspace_mode"`
}

// AddMemoryInput describes a governed visitor memory entry with conflict key, durability tier, status, and optional TTL.
type AddMemoryInput struct {
	Category   string
	Content    string
	Source     string // "auto" | "operator"
	MemoryKey  string // Non-empty enables keyed conflict resolution (superseding previous active entry).
	Tier       string // "stable" | "ephemeral"
	Status     string // "active" | "pending" (defaults to "active")
	Confidence float64
	TTL        time.Duration // Optional expiration duration (auto-applied for ephemeral memories when <= 0).
	Generation int32         // Optional write-generation fence when > 0.
}

// UpdateMemoryInput updates an existing visitor memory entry from Desk.
type UpdateMemoryInput struct {
	Category string `json:"category"`
	Content  string `json:"content"`
	Tier     string `json:"tier"`
}

// Service manages governed cross-session visitor memories with tiered durability, TTL expiry,
// semantic pgvector hybrid recall, conflict supersede chains, and debounced LLM distillation.
type Service struct {
	pool           *pgxpool.Pool
	queries        memoryStore
	embedder       TextEmbedder
	router         *adkruntime.ResilientRouter
	settingsReader SettingsReader
	auditRecorder  AuditRecorder
	logger         *slog.Logger
	now            func() time.Time

	workerMu     sync.Mutex
	workerCancel context.CancelFunc
	workerWG     sync.WaitGroup
}

// NewService creates a memory Service over PostgreSQL sqlc queries.
func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: sqlcMemoryStore{Queries: queries}, now: time.Now}
}

func newServiceWithStore(store memoryStore, nowFn func() time.Time) *Service {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{queries: store, now: nowFn}
}

// SetPool attaches a pgx pool for transactional writes and worker locking.
func (s *Service) SetPool(pool *pgxpool.Pool) { s.pool = pool }

// SetEmbedder attaches an embedding provider for 1536-dim pgvector storage & hybrid recall.
func (s *Service) SetEmbedder(emb TextEmbedder) { s.embedder = emb }

// SetRouter attaches the multi-tier LLM router used for background conversation distillation.
func (s *Service) SetRouter(r *adkruntime.ResilientRouter) { s.router = r }

// SetSettingsReader attaches a workspace memory config resolver.
func (s *Service) SetSettingsReader(fn SettingsReader) { s.settingsReader = fn }

// SetAuditRecorder attaches an audit event logger.
func (s *Service) SetAuditRecorder(fn AuditRecorder) { s.auditRecorder = fn }

// SetLogger attaches a structured logger for worker diagnostics.
func (s *Service) SetLogger(l *slog.Logger) { s.logger = l }

func (s *Service) withTx(ctx context.Context, fn func(q memoryStore) error) error {
	if s.pool == nil {
		return fn(s.queries)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(sqlcMemoryStore{Queries: sqlc.New(tx)}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) workspaceConfig(ctx context.Context, workspaceID uuid.UUID) WorkspaceMemoryConfig {
	def := WorkspaceMemoryConfig{
		Mode:                ModeAuto,
		ExtractDelaySeconds: 60,
		VectorRecall:        true,
	}
	if s.settingsReader == nil || workspaceID == uuid.Nil {
		return def
	}
	cfg, err := s.settingsReader(ctx, workspaceID)
	if err != nil {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case ModeOff, ModeRulesOnly, ModeAuto:
		def.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	}
	if cfg.ExtractDelaySeconds >= 0 && cfg.ExtractDelaySeconds <= 3600 {
		def.ExtractDelaySeconds = cfg.ExtractDelaySeconds
	}
	def.VectorRecall = cfg.VectorRecall
	def.Instructions = truncateRunes(strings.TrimSpace(cfg.Instructions), 1000)
	return def
}

func (s *Service) visitorState(ctx context.Context, workspaceID, visitorID uuid.UUID) (bool, int32) {
	st, err := s.queries.GetVisitorMemoryState(ctx, sqlc.GetVisitorMemoryStateParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		return true, 1
	}
	gen := int32(1)
	if st.Generation > 0 {
		gen = st.Generation
	}
	return st.Enabled, gen
}

// List returns active, non-expired memories for visitorID ordered by authority & durability.
func (s *Service) List(ctx context.Context, workspaceID, visitorID uuid.UUID) ([]MemoryItem, error) {
	rows, err := s.listActiveRows(ctx, workspaceID, visitorID)
	if err != nil {
		return nil, err
	}
	return toMemoryItems(rows), nil
}

func (s *Service) listActiveRows(ctx context.Context, workspaceID, visitorID uuid.UUID) ([]memoryRow, error) {
	rows, err := s.queries.ListVisitorMemories(ctx, sqlc.ListVisitorMemoriesParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list visitor memories", err)
	}
	now := s.now()
	active := make([]memoryRow, 0, len(rows))
	for _, m := range rows {
		if m.Status != "" && m.Status != StatusActive {
			continue
		}
		if m.ExpiresAt.Valid && !m.ExpiresAt.Time.After(now) {
			continue
		}
		active = append(active, m)
	}
	return active, nil
}

// ListBundle returns active memories, pending inferences, optional historical superseded entries, and visitor toggles.
func (s *Service) ListBundle(ctx context.Context, workspaceID, visitorID uuid.UUID, includeHistory bool) (MemoryBundle, error) {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	visPG := pgtype.UUID{Bytes: visitorID, Valid: true}

	activeRows, err := s.listActiveRows(ctx, workspaceID, visitorID)
	if err != nil {
		return MemoryBundle{}, err
	}
	pendingRows, err := s.queries.ListVisitorMemoriesByStatus(ctx, sqlc.ListVisitorMemoriesByStatusParams{
		WorkspaceID: wsPG,
		VisitorID:   visPG,
		Column3:     StatusPending,
		Limit:       50,
	})
	if err != nil {
		return MemoryBundle{}, apperror.Internal("list pending visitor memories", err)
	}

	var historyItems []MemoryItem
	if includeHistory {
		histRows, hErr := s.queries.ListVisitorMemoriesByStatus(ctx, sqlc.ListVisitorMemoriesByStatusParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
			Column3:     StatusSuperseded,
			Limit:       50,
		})
		if hErr != nil {
			return MemoryBundle{}, apperror.Internal("list superseded visitor memories", hErr)
		}
		historyItems = toMemoryItems(histRows)
	}

	enabled, gen := s.visitorState(ctx, workspaceID, visitorID)
	wsCfg := s.workspaceConfig(ctx, workspaceID)

	return MemoryBundle{
		Memories:             toMemoryItems(activeRows),
		Pending:              toMemoryItems(pendingRows),
		History:              historyItems,
		VisitorMemoryEnabled: enabled,
		Generation:           gen,
		WorkspaceMode:        wsCfg.Mode,
	}, nil
}

// Add records a visitor memory using default governance rules (stable active tier, confidence inferred from source).
func (s *Service) Add(ctx context.Context, workspaceID, visitorID uuid.UUID, category, content, source string) (MemoryItem, error) {
	return s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
		Category: category,
		Content:  content,
		Source:   source,
		Tier:     TierStable,
	})
}

// AddGoverned persists a governed visitor memory with secret scrubbing, suppression checking,
// pgvector embedding computation, confidence hierarchy, and keyed superseded chain tracking.
func (s *Service) AddGoverned(ctx context.Context, workspaceID, visitorID uuid.UUID, in AddMemoryInput) (MemoryItem, error) {
	cleaned, err := sanitizeMemoryContent(in.Content)
	if err != nil {
		return MemoryItem{}, err
	}
	category := normalizeCategory(in.Category)
	source := normalizeSource(in.Source)
	tier := normalizeTier(in.Tier)
	status := normalizeWritableStatus(in.Status)
	memoryKey := strings.ToLower(strings.TrimSpace(in.MemoryKey))

	confidence := in.Confidence
	if confidence <= 0 {
		switch {
		case source == "operator":
			confidence = confidenceOperator
		case status == StatusPending:
			confidence = confidenceInferred
		default:
			confidence = confidenceAuto
		}
	}

	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	visPG := pgtype.UUID{Bytes: visitorID, Valid: true}

	visitorEnabled, currentGen := s.visitorState(ctx, workspaceID, visitorID)
	if source == "auto" {
		if !visitorEnabled {
			return MemoryItem{}, ErrMemoryDisabled
		}
		if in.Generation > 0 && in.Generation != currentGen {
			return MemoryItem{}, apperror.Conflict("stale_memory_generation", "客户记忆代次已过期，跳过写入")
		}
		suppressed, sErr := s.queries.HasActiveMemorySuppression(ctx, sqlc.HasActiveMemorySuppressionParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
			Column3:     contentHash(cleaned),
			Column4:     memoryKey,
		})
		if sErr == nil && suppressed {
			return MemoryItem{}, ErrMemorySuppressed
		}
	}

	var expiresAt pgtype.Timestamptz
	ttl := in.TTL
	if ttl <= 0 && tier == TierEphemeral {
		ttl = defaultEphemeralTT
	}
	if ttl > 0 {
		expiresAt = pgtype.Timestamptz{Time: s.now().Add(ttl), Valid: true}
	}

	if memoryKey != "" && status == StatusActive {
		var saved memoryRow
		txErr := s.withTx(ctx, func(q memoryStore) error {
			existing, getErr := q.GetActiveVisitorMemoryByKey(ctx, sqlc.GetActiveVisitorMemoryByKeyParams{
				WorkspaceID: wsPG,
				VisitorID:   visPG,
				MemoryKey:   memoryKey,
			})
			if getErr == nil {
				if confidence < existing.Confidence {
					saved = existing
					return nil
				}
				if normalizeForHash(existing.Content) == normalizeForHash(cleaned) &&
					existing.Category == category &&
					existing.Tier == tier {
					saved = existing
					return nil
				}
				// Release the active partial unique index cleanly before creating the replacement row.
				if err := q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
					ID:           existing.ID,
					WorkspaceID:  wsPG,
					SupersededBy: pgtype.UUID{},
				}); err != nil {
					return err
				}
			} else if !errors.Is(getErr, pgx.ErrNoRows) {
				return getErr
			}

			vec := s.computeEmbedding(ctx, cleaned)
			created, createErr := q.CreateVisitorMemory(ctx, sqlc.CreateVisitorMemoryParams{
				WorkspaceID: wsPG,
				VisitorID:   visPG,
				Category:    category,
				Content:     cleaned,
				Source:      source,
				Confidence:  confidence,
				MemoryKey:   memoryKey,
				Tier:        tier,
				ExpiresAt:   expiresAt,
				Status:      StatusActive,
				Embedding:   vec,
				Generation:  currentGen,
			})
			if createErr != nil {
				return createErr
			}
			if getErr == nil && existing.ID.Valid {
				if err := q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
					ID:           existing.ID,
					WorkspaceID:  wsPG,
					SupersededBy: created.ID,
				}); err != nil {
					return err
				}
			}
			saved = created
			return nil
		})
		if txErr != nil {
			return MemoryItem{}, apperror.Internal("upsert visitor memory", txErr)
		}
		return toMemoryItem(saved), nil
	}

	// Deduplicate against identical active entries (or pending entries when saving inferred memory).
	existingActive, _ := s.listActiveRows(ctx, workspaceID, visitorID)
	for _, m := range existingActive {
		if normalizeForHash(m.Content) == normalizeForHash(cleaned) {
			return toMemoryItem(m), nil
		}
	}
	if status == StatusPending {
		existingPending, _ := s.queries.ListVisitorMemoriesByStatus(ctx, sqlc.ListVisitorMemoriesByStatusParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
			Column3:     StatusPending,
			Limit:       50,
		})
		for _, m := range existingPending {
			if normalizeForHash(m.Content) == normalizeForHash(cleaned) ||
				(memoryKey != "" && m.MemoryKey == memoryKey) {
				return toMemoryItem(m), nil
			}
		}
	}

	vec := s.computeEmbedding(ctx, cleaned)
	row, err := s.queries.CreateVisitorMemory(ctx, sqlc.CreateVisitorMemoryParams{
		WorkspaceID: wsPG,
		VisitorID:   visPG,
		Category:    category,
		Content:     cleaned,
		Source:      source,
		Confidence:  confidence,
		MemoryKey:   memoryKey,
		Tier:        tier,
		ExpiresAt:   expiresAt,
		Status:      status,
		Embedding:   vec,
		Generation:  currentGen,
	})
	if err != nil {
		return MemoryItem{}, apperror.Internal("create visitor memory", err)
	}
	return toMemoryItem(row), nil
}

// Update edits an existing visitor memory from Desk, elevating it to operator authority (1.0)
// and refreshing its embedding vector.
func (s *Service) Update(ctx context.Context, workspaceID, memoryID uuid.UUID, in UpdateMemoryInput) (MemoryItem, error) {
	cleaned, err := sanitizeMemoryContent(in.Content)
	if err != nil {
		return MemoryItem{}, err
	}
	existing, err := s.queries.GetVisitorMemoryByID(ctx, sqlc.GetVisitorMemoryByIDParams{
		ID:          pgtype.UUID{Bytes: memoryID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return MemoryItem{}, apperror.NotFound("memory_not_found", "客户记忆不存在")
	}
	category := existing.Category
	if strings.TrimSpace(in.Category) != "" {
		category = normalizeCategory(in.Category)
	}
	tier := existing.Tier
	if strings.TrimSpace(in.Tier) != "" {
		tier = normalizeTier(in.Tier)
	}
	var expiresAt pgtype.Timestamptz
	if tier == TierEphemeral {
		if existing.ExpiresAt.Valid {
			expiresAt = existing.ExpiresAt
		} else {
			expiresAt = pgtype.Timestamptz{Time: s.now().Add(defaultEphemeralTT), Valid: true}
		}
	}
	vec := s.computeEmbedding(ctx, cleaned)
	row, err := s.queries.UpdateVisitorMemoryContent(ctx, sqlc.UpdateVisitorMemoryContentParams{
		ID:          pgtype.UUID{Bytes: memoryID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Category:    category,
		Content:     cleaned,
		Tier:        tier,
		Source:      "operator",
		Confidence:  confidenceOperator,
		ExpiresAt:   expiresAt,
		Embedding:   vec,
	})
	if err != nil {
		return MemoryItem{}, apperror.Internal("update visitor memory", err)
	}
	return toMemoryItem(row), nil
}

// Approve confirms a pending memory inference, promoting it to active with operator confidence (1.0)
// and superseding any prior active entry sharing its memory_key.
func (s *Service) Approve(ctx context.Context, workspaceID, memoryID uuid.UUID) (MemoryItem, error) {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	memPG := pgtype.UUID{Bytes: memoryID, Valid: true}

	var promoted memoryRow
	txErr := s.withTx(ctx, func(q memoryStore) error {
		pendingRow, err := q.GetVisitorMemoryByID(ctx, sqlc.GetVisitorMemoryByIDParams{
			ID:          memPG,
			WorkspaceID: wsPG,
		})
		if err != nil || pendingRow.Status != StatusPending {
			return apperror.NotFound("memory_not_pending", "待确认记忆不存在或已处理")
		}
		_, gen := s.visitorState(ctx, workspaceID, uuid.UUID(pendingRow.VisitorID.Bytes))
		var activeOld pgtype.UUID
		if strings.TrimSpace(pendingRow.MemoryKey) != "" {
			if existing, kErr := q.GetActiveVisitorMemoryByKey(ctx, sqlc.GetActiveVisitorMemoryByKeyParams{
				WorkspaceID: wsPG,
				VisitorID:   pendingRow.VisitorID,
				MemoryKey:   pendingRow.MemoryKey,
			}); kErr == nil {
				activeOld = existing.ID
				if err := q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
					ID:           existing.ID,
					WorkspaceID:  wsPG,
					SupersededBy: pgtype.UUID{},
				}); err != nil {
					return err
				}
			}
		}
		row, err := q.PromotePendingVisitorMemory(ctx, sqlc.PromotePendingVisitorMemoryParams{
			ID:          memPG,
			WorkspaceID: wsPG,
			Generation:  gen,
		})
		if err != nil {
			return err
		}
		if activeOld.Valid {
			if err := q.MarkVisitorMemorySuperseded(ctx, sqlc.MarkVisitorMemorySupersededParams{
				ID:           activeOld,
				WorkspaceID:  wsPG,
				SupersededBy: row.ID,
			}); err != nil {
				return err
			}
		}
		promoted = row
		return nil
	})
	if txErr != nil {
		if appErr, ok := errors.AsType[*apperror.Error](txErr); ok {
			return MemoryItem{}, appErr
		}
		return MemoryItem{}, apperror.Internal("approve pending visitor memory", txErr)
	}
	return toMemoryItem(promoted), nil
}

// Reject archives a pending memory inference and records a 30-day suppression entry
// so background distillation does not re-propose the rejected guess.
func (s *Service) Reject(ctx context.Context, workspaceID, memoryID uuid.UUID) error {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	memPG := pgtype.UUID{Bytes: memoryID, Valid: true}
	row, err := s.queries.GetVisitorMemoryByID(ctx, sqlc.GetVisitorMemoryByIDParams{
		ID:          memPG,
		WorkspaceID: wsPG,
	})
	if err != nil {
		return apperror.NotFound("memory_not_found", "客户记忆不存在")
	}
	n, err := s.queries.MarkVisitorMemoryArchived(ctx, sqlc.MarkVisitorMemoryArchivedParams{
		ID:          memPG,
		WorkspaceID: wsPG,
	})
	if err != nil {
		return apperror.Internal("reject visitor memory", err)
	}
	if n == 0 {
		return apperror.NotFound("memory_not_found", "客户记忆不存在")
	}
	_ = s.queries.UpsertVisitorMemorySuppression(ctx, sqlc.UpsertVisitorMemorySuppressionParams{
		WorkspaceID: wsPG,
		VisitorID:   row.VisitorID,
		ContentHash: contentHash(row.Content),
		MemoryKey:   row.MemoryKey,
		Reason:      "rejected",
		ExpiresAt:   pgtype.Timestamptz{Time: s.now().Add(suppressionTTL), Valid: true},
	})
	return nil
}

// Delete removes a memory entry and records a 30-day suppression entry.
func (s *Service) Delete(ctx context.Context, workspaceID, memoryID uuid.UUID) error {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	memPG := pgtype.UUID{Bytes: memoryID, Valid: true}
	existing, _ := s.queries.GetVisitorMemoryByID(ctx, sqlc.GetVisitorMemoryByIDParams{
		ID:          memPG,
		WorkspaceID: wsPG,
	})
	n, err := s.queries.DeleteVisitorMemory(ctx, sqlc.DeleteVisitorMemoryParams{
		ID:          memPG,
		WorkspaceID: wsPG,
	})
	if err != nil {
		return apperror.Internal("delete visitor memory", err)
	}
	if n == 0 {
		return apperror.NotFound("memory_not_found", "客户记忆不存在")
	}
	if existing.VisitorID.Valid && strings.TrimSpace(existing.Content) != "" {
		_ = s.queries.UpsertVisitorMemorySuppression(ctx, sqlc.UpsertVisitorMemorySuppressionParams{
			WorkspaceID: wsPG,
			VisitorID:   existing.VisitorID,
			ContentHash: contentHash(existing.Content),
			MemoryKey:   existing.MemoryKey,
			Reason:      "deleted",
			ExpiresAt:   pgtype.Timestamptz{Time: s.now().Add(suppressionTTL), Valid: true},
		})
	}
	return nil
}

// SetVisitorEnabled toggles per-visitor long-term memory capture and recall.
func (s *Service) SetVisitorEnabled(ctx context.Context, workspaceID, visitorID uuid.UUID, enabled bool) (sqlc.VisitorMemoryState, error) {
	st, err := s.queries.UpsertVisitorMemoryState(ctx, sqlc.UpsertVisitorMemoryStateParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
		Enabled:     enabled,
	})
	if err != nil {
		return sqlc.VisitorMemoryState{}, apperror.Internal("update visitor memory state", err)
	}
	return st, nil
}

// ClearVisitorMemories atomically wipes all memories & suppressions for visitorID,
// bumps write generation to block in-flight distillations, advances extraction watermarks,
// and logs redacted audit metadata.
func (s *Service) ClearVisitorMemories(ctx context.Context, workspaceID, visitorID uuid.UUID, actorType, actorID string) (int32, error) {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	visPG := pgtype.UUID{Bytes: visitorID, Valid: true}
	var newGen int32

	txErr := s.withTx(ctx, func(q memoryStore) error {
		if err := q.DeleteVisitorMemoriesByVisitor(ctx, sqlc.DeleteVisitorMemoriesByVisitorParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
		}); err != nil {
			return err
		}
		if err := q.DeleteVisitorMemorySuppressionsByVisitor(ctx, sqlc.DeleteVisitorMemorySuppressionsByVisitorParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
		}); err != nil {
			return err
		}
		st, err := q.BumpVisitorMemoryGeneration(ctx, sqlc.BumpVisitorMemoryGenerationParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
		})
		if err != nil {
			return err
		}
		newGen = st.Generation
		if err := q.ResetMemoryExtractionJobsForVisitor(ctx, sqlc.ResetMemoryExtractionJobsForVisitorParams{
			WorkspaceID: wsPG,
			VisitorID:   visPG,
			Generation:  newGen,
		}); err != nil {
			return err
		}
		return nil
	})
	if txErr != nil {
		return 0, apperror.Internal("clear visitor memories", txErr)
	}

	if s.auditRecorder != nil {
		_ = s.auditRecorder(ctx, workspaceID, actorType, actorID, "memory.visitor_cleared", "visitor", visitorID.String(), map[string]any{
			"generation": newGen,
		})
	}
	return newGen, nil
}

func toMemoryItem(m memoryRow) MemoryItem {
	var exp *time.Time
	if m.ExpiresAt.Valid {
		t := m.ExpiresAt.Time.UTC()
		exp = &t
	}
	var supersededBy string
	if m.SupersededBy.Valid {
		supersededBy = uuid.UUID(m.SupersededBy.Bytes).String()
	}
	status := cmp.Or(m.Status, StatusActive)
	gen := m.Generation
	if gen <= 0 {
		gen = 1
	}
	return MemoryItem{
		ID:           uuid.UUID(m.ID.Bytes).String(),
		WorkspaceID:  uuid.UUID(m.WorkspaceID.Bytes).String(),
		VisitorID:    uuid.UUID(m.VisitorID.Bytes).String(),
		Category:     m.Category,
		Content:      m.Content,
		Source:       m.Source,
		Confidence:   m.Confidence,
		MemoryKey:    m.MemoryKey,
		Tier:         m.Tier,
		Status:       status,
		SupersededBy: supersededBy,
		Generation:   gen,
		ExpiresAt:    exp,
		CreatedAt:    m.CreatedAt.Time.UTC(),
		UpdatedAt:    m.UpdatedAt.Time.UTC(),
	}
}

func toMemoryItems(rows []memoryRow) []MemoryItem {
	out := make([]MemoryItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, toMemoryItem(r))
	}
	return out
}

func (s *Service) computeEmbedding(ctx context.Context, text string) pgvector.Vector {
	if s.embedder == nil || strings.TrimSpace(text) == "" {
		return pgvector.Vector{}
	}
	embCtx, cancel := context.WithTimeout(ctx, embedWriteTimeout)
	defer cancel()
	return s.embedder.Embed(embCtx, text)
}

func sanitizeMemoryContent(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", apperror.BadRequest("empty_memory", "记忆内容不能为空")
	}
	redacted := strings.TrimSpace(redact.Redact(trimmed))
	collapsed := strings.Join(strings.Fields(redacted), " ")
	stripped := strings.TrimSpace(strings.ReplaceAll(collapsed, "[REDACTED]", ""))
	if stripped == "" {
		return "", ErrSensitiveContent
	}
	return truncateRunes(collapsed, maxMemoryRunes), nil
}

func normalizeForHash(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(normalizeForHash(content)))
	return hex.EncodeToString(sum[:])
}

func normalizeCategory(c string) string {
	allowed := []string{CategoryProfile, CategoryPreference, CategoryFact, CategoryInvoice, CategoryRisk}
	norm := strings.ToLower(strings.TrimSpace(c))
	if slices.Contains(allowed, norm) {
		return norm
	}
	return CategoryFact
}

func normalizeSource(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "operator") {
		return "operator"
	}
	return cmp.Or(strings.ToLower(strings.TrimSpace(s)), "auto")
}

func normalizeTier(t string) string {
	if strings.EqualFold(strings.TrimSpace(t), TierEphemeral) {
		return TierEphemeral
	}
	return TierStable
}

func normalizeWritableStatus(st string) string {
	if strings.EqualFold(strings.TrimSpace(st), StatusPending) {
		return StatusPending
	}
	return StatusActive
}

func categoryLabel(c string, en bool) string {
	switch c {
	case CategoryProfile:
		if en {
			return "Profile"
		}
		return "客户档案"
	case CategoryPreference:
		if en {
			return "Preference"
		}
		return "服务偏好"
	case CategoryInvoice:
		if en {
			return "Invoice"
		}
		return "开票信息"
	case CategoryRisk:
		if en {
			return "Attention"
		}
		return "重点关注"
	default:
		if en {
			return "Fact"
		}
		return "客户事实"
	}
}

func truncateRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
