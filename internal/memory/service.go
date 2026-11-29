package memory

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	TierStable    = "stable"
	TierEphemeral = "ephemeral"

	confidenceOperator = 1.0
	confidenceAuto     = 0.8
	minInjectConf      = 0.5
	defaultEphemeralTT = 7 * 24 * time.Hour
)

type memoryStore interface {
	ListVisitorMemories(ctx context.Context, arg sqlc.ListVisitorMemoriesParams) ([]sqlc.VisitorMemory, error)
	CreateVisitorMemory(ctx context.Context, arg sqlc.CreateVisitorMemoryParams) (sqlc.VisitorMemory, error)
	UpsertVisitorMemoryByKey(ctx context.Context, arg sqlc.UpsertVisitorMemoryByKeyParams) (sqlc.VisitorMemory, error)
	DeleteVisitorMemory(ctx context.Context, arg sqlc.DeleteVisitorMemoryParams) (int64, error)
}

// AddMemoryInput describes a governed visitor memory entry with conflict key, durability tier, and optional TTL.
type AddMemoryInput struct {
	Category   string
	Content    string
	Source     string // "auto" | "operator"
	MemoryKey  string // Non-empty enables keyed conflict resolution (in-place update instead of duplicate drift).
	Tier       string // "stable" | "ephemeral"
	Confidence float64
	TTL        time.Duration // Optional expiration duration (auto-applied for ephemeral memories when <= 0).
}

// Service manages governed cross-session visitor memories with tiered durability, TTL expiry, and conflict resolution.
type Service struct {
	queries memoryStore
	now     func() time.Time
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries, now: time.Now}
}

func newServiceWithStore(store memoryStore, nowFn func() time.Time) *Service {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{queries: store, now: nowFn}
}

func (s *Service) List(ctx context.Context, workspaceID, visitorID uuid.UUID) ([]sqlc.VisitorMemory, error) {
	rows, err := s.queries.ListVisitorMemories(ctx, sqlc.ListVisitorMemoriesParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list visitor memories", err)
	}
	now := s.now()
	active := make([]sqlc.VisitorMemory, 0, len(rows))
	for _, m := range rows {
		if m.ExpiresAt.Valid && !m.ExpiresAt.Time.After(now) {
			continue
		}
		active = append(active, m)
	}
	return active, nil
}

// Add records a visitor memory using default governance rules (stable tier, confidence inferred from source).
func (s *Service) Add(ctx context.Context, workspaceID, visitorID uuid.UUID, category, content, source string) (sqlc.VisitorMemory, error) {
	return s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
		Category: category,
		Content:  content,
		Source:   source,
		Tier:     TierStable,
	})
}

// AddGoverned persists a governed visitor memory with keyed conflict resolution, confidence hierarchy, and TTL support.
func (s *Service) AddGoverned(ctx context.Context, workspaceID, visitorID uuid.UUID, in AddMemoryInput) (sqlc.VisitorMemory, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return sqlc.VisitorMemory{}, apperror.BadRequest("empty_memory", "记忆内容不能为空")
	}
	category := normalizeCategory(in.Category)
	source := normalizeSource(in.Source)
	tier := normalizeTier(in.Tier)
	memoryKey := strings.ToLower(strings.TrimSpace(in.MemoryKey))

	confidence := in.Confidence
	if confidence <= 0 {
		if source == "operator" {
			confidence = confidenceOperator
		} else {
			confidence = confidenceAuto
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

	if memoryKey != "" {
		row, err := s.queries.UpsertVisitorMemoryByKey(ctx, sqlc.UpsertVisitorMemoryByKeyParams{
			WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
			VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
			Category:    category,
			Content:     content,
			Source:      source,
			Confidence:  confidence,
			MemoryKey:   memoryKey,
			Tier:        tier,
			ExpiresAt:   expiresAt,
		})
		if err != nil {
			return sqlc.VisitorMemory{}, apperror.Internal("upsert visitor memory", err)
		}
		return row, nil
	}

	// Avoid duplicate identical unkeyed memory lines for the same visitor.
	existing, _ := s.List(ctx, workspaceID, visitorID)
	for _, m := range existing {
		if strings.EqualFold(strings.TrimSpace(m.Content), content) {
			return m, nil
		}
	}

	row, err := s.queries.CreateVisitorMemory(ctx, sqlc.CreateVisitorMemoryParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
		Category:    category,
		Content:     content,
		Source:      source,
		Confidence:  confidence,
		MemoryKey:   "",
		Tier:        tier,
		ExpiresAt:   expiresAt,
	})
	if err != nil {
		return sqlc.VisitorMemory{}, apperror.Internal("create visitor memory", err)
	}
	return row, nil
}

func (s *Service) Delete(ctx context.Context, workspaceID, memoryID uuid.UUID) error {
	n, err := s.queries.DeleteVisitorMemory(ctx, sqlc.DeleteVisitorMemoryParams{
		ID:          pgtype.UUID{Bytes: memoryID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("delete visitor memory", err)
	}
	if n == 0 {
		return apperror.NotFound("memory_not_found", "客户记忆不存在")
	}
	return nil
}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	phoneRe = regexp.MustCompile(`1[3-9]\d{9}`)
	taxRe   = regexp.MustCompile(`[0-9A-Z]{15,20}`)
)

// ExtractAndSave inspects a visitor message and records governed customer facts:
// durable identifiers/preferences use keyed stable entries (in-place conflict resolution),
// while one-off situational context ("这次/临时/急用/出差") is stored as 7-day ephemeral memory.
func (s *Service) ExtractAndSave(ctx context.Context, workspaceID, visitorID uuid.UUID, text string) {
	text = strings.TrimSpace(text)
	if text == "" || visitorID == uuid.Nil {
		return
	}

	isOneOff := strings.Contains(text, "这次") || strings.Contains(text, "本次") || strings.Contains(text, "临时")

	if email := emailRe.FindString(text); email != "" {
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  "invoice",
			Content:   "常用接收邮箱：" + email,
			Source:    "auto",
			MemoryKey: "email",
			Tier:      TierStable,
		})
	}
	if phone := phoneRe.FindString(text); phone != "" {
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  "fact",
			Content:   "联系电话：" + phone,
			Source:    "auto",
			MemoryKey: "phone",
			Tier:      TierStable,
		})
	}
	if strings.Contains(text, "抬头") || (strings.Contains(text, "公司") && strings.Contains(text, "发票")) {
		if tax := taxRe.FindString(text); tax != "" {
			_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
				Category:  "invoice",
				Content:   "企业税号：" + tax,
				Source:    "auto",
				MemoryKey: "tax_id",
				Tier:      TierStable,
			})
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  "invoice",
			Content:   "曾要求企业发票抬头（" + truncateRunes(text, 48) + "）",
			Source:    "auto",
			MemoryKey: "invoice_title",
			Tier:      TierStable,
		})
	}
	if strings.Contains(text, "顺丰") || strings.Contains(text, "不要放驿站") || strings.Contains(text, "送货上门") {
		tier := TierStable
		memKey := "shipping_pref"
		if isOneOff {
			tier = TierEphemeral
			memKey = "shipping_temp"
		}
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  "preference",
			Content:   "配送偏好：" + truncateRunes(text, 48),
			Source:    "auto",
			MemoryKey: memKey,
			Tier:      tier,
		})
	}
	if strings.Contains(text, "急用") || strings.Contains(text, "出差") || strings.Contains(text, "投诉") || strings.Contains(text, "12315") {
		_, _ = s.AddGoverned(ctx, workspaceID, visitorID, AddMemoryInput{
			Category:  "risk",
			Content:   "高时效/敏感诉求：" + truncateRunes(text, 48),
			Source:    "auto",
			MemoryKey: "temp_urgency",
			Tier:      TierEphemeral,
			TTL:       defaultEphemeralTT,
		})
	}
}

// NewContextProvider injects active, confidence-filtered visitor memories into every Assistant turn.
func (s *Service) NewContextProvider() assistant.ContextProvider {
	return func(ctx context.Context, _ string) (string, error) {
		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok || tc.WorkspaceID == uuid.Nil || tc.VisitorID == uuid.Nil {
			return "", nil
		}
		rows, err := s.List(ctx, tc.WorkspaceID, tc.VisitorID)
		if err != nil || len(rows) == 0 {
			return "", nil
		}
		filtered := make([]sqlc.VisitorMemory, 0, min(len(rows), 8))
		for _, m := range rows {
			if m.Confidence < minInjectConf {
				continue
			}
			filtered = append(filtered, m)
			if len(filtered) >= 8 {
				break
			}
		}
		if len(filtered) == 0 {
			return "", nil
		}
		var sb strings.Builder
		sb.WriteString("## 客户历史档案与治理记忆（跨会话）\n")
		for _, m := range filtered {
			tierTag := "长期"
			if m.Tier == TierEphemeral {
				tierTag = "近期临时"
			}
			fmt.Fprintf(&sb, "- [%s·%s] %s\n", categoryLabel(m.Category), tierTag, m.Content)
		}
		sb.WriteString("请在回复时自然参考上述已确认信息（优先尊重「长期」画像，「近期临时」仅作为当前上下文参考），避免重复询问已知邮箱/抬头/偏好。\n")
		return sb.String(), nil
	}
}

func normalizeCategory(c string) string {
	allowed := []string{"preference", "fact", "invoice", "risk"}
	if slices.Contains(allowed, c) {
		return c
	}
	return "fact"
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

func categoryLabel(c string) string {
	switch c {
	case "preference":
		return "服务偏好"
	case "invoice":
		return "开票信息"
	case "risk":
		return "重点关注"
	default:
		return "客户事实"
	}
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
