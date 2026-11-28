package memory

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/9Ashwin/relaydesk/internal/apperror"
	"github.com/9Ashwin/relaydesk/internal/assistant"
	"github.com/9Ashwin/relaydesk/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/agent/textsearch"
)

// Service manages cross-session long-term visitor memories (preferences, invoice info, confirmed facts).
type Service struct {
	queries *sqlc.Queries
}

func NewService(queries *sqlc.Queries) *Service {
	return &Service{queries: queries}
}

func (s *Service) List(ctx context.Context, workspaceID, visitorID uuid.UUID) ([]sqlc.VisitorMemory, error) {
	rows, err := s.queries.ListVisitorMemories(ctx, sqlc.ListVisitorMemoriesParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
	})
	if err != nil {
		return nil, apperror.Internal("list visitor memories", err)
	}
	return rows, nil
}

func (s *Service) Add(ctx context.Context, workspaceID, visitorID uuid.UUID, category, content, source string) (sqlc.VisitorMemory, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return sqlc.VisitorMemory{}, apperror.BadRequest("empty_memory", "记忆内容不能为空")
	}
	category = normalizeCategory(category)
	source = cmp.Or(strings.TrimSpace(source), "operator")

	// Avoid duplicate identical memory lines for the same visitor.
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
		Confidence:  1.0,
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

// ExtractAndSave inspects a visitor message and automatically records durable customer facts/preferences.
func (s *Service) ExtractAndSave(ctx context.Context, workspaceID, visitorID uuid.UUID, text string) {
	text = strings.TrimSpace(text)
	if text == "" || visitorID == uuid.Nil {
		return
	}

	if email := emailRe.FindString(text); email != "" {
		_, _ = s.Add(ctx, workspaceID, visitorID, "invoice", "常用接收邮箱："+email, "auto")
	}
	if phone := phoneRe.FindString(text); phone != "" {
		_, _ = s.Add(ctx, workspaceID, visitorID, "fact", "联系电话："+phone, "auto")
	}
	if strings.Contains(text, "抬头") || strings.Contains(text, "公司") && strings.Contains(text, "发票") {
		if tax := taxRe.FindString(text); tax != "" {
			_, _ = s.Add(ctx, workspaceID, visitorID, "invoice", "企业税号："+tax, "auto")
		}
		_, _ = s.Add(ctx, workspaceID, visitorID, "invoice", "曾要求企业发票抬头（"+truncateRunes(text, 48)+"）", "auto")
	}
	if strings.Contains(text, "顺丰") || strings.Contains(text, "不要放驿站") || strings.Contains(text, "送货上门") {
		_, _ = s.Add(ctx, workspaceID, visitorID, "preference", "配送偏好："+truncateRunes(text, 48), "auto")
	}
	if strings.Contains(text, "急用") || strings.Contains(text, "出差") || strings.Contains(text, "投诉") || strings.Contains(text, "12315") {
		_, _ = s.Add(ctx, workspaceID, visitorID, "risk", "高时效/敏感诉求："+truncateRunes(text, 48), "auto")
	}
}

// NewMAFContextProvider injects confirmed cross-session visitor memories into every Assistant turn.
func (s *Service) NewMAFContextProvider() agent.ContextProvider {
	return textsearch.NewContextProvider(
		func(ctx context.Context, _ string) ([]textsearch.Result, error) {
			tc, ok := assistant.TurnContextFrom(ctx)
			if !ok || tc.WorkspaceID == uuid.Nil || tc.VisitorID == uuid.Nil {
				return nil, nil
			}
			rows, err := s.List(ctx, tc.WorkspaceID, tc.VisitorID)
			if err != nil || len(rows) == 0 {
				return nil, nil
			}
			limit := min(len(rows), 8)
			results := make([]textsearch.Result, 0, limit)
			for _, m := range rows[:limit] {
				results = append(results, textsearch.Result{
					SourceName: categoryLabel(m.Category),
					Text:       m.Content,
				})
			}
			return results, nil
		},
		textsearch.Config{
			SearchTime: textsearch.BeforeInvoke,
			ContextFormatter: func(results []textsearch.Result) (string, error) {
				if len(results) == 0 {
					return "", nil
				}
				var sb strings.Builder
				sb.WriteString("## 客户历史档案与长期记忆（跨会话）\n")
				for _, r := range results {
					fmt.Fprintf(&sb, "- [%s] %s\n", r.SourceName, r.Text)
				}
				sb.WriteString("请在回复时自然参考上述已知信息，避免向客户重复询问已提供的邮箱/抬头/偏好。\n")
				return sb.String(), nil
			},
		},
	)
}

func normalizeCategory(c string) string {
	allowed := []string{"preference", "fact", "invoice", "risk"}
	if slices.Contains(allowed, c) {
		return c
	}
	return "fact"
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
