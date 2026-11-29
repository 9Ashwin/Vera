package opspro

import (
	"cmp"
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/google/uuid"
)

// CannedResponse represents a reusable /short_code quick-reply template for support Operators.
type CannedResponse struct {
	ID        string    `json:"id"`
	ShortCode string    `json:"short_code"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Category  string    `json:"category"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UpsertCannedResponseInput validates and saves a /short_code quick-reply template.
type UpsertCannedResponseInput struct {
	ShortCode string `json:"short_code"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Category  string `json:"category"`
}

var shortCodeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func normalizeShortCode(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
	return strings.ToLower(s)
}

// EnsureDefaultCannedResponses seeds starter bilingual /shortcut replies idempotently per workspace.
func (s *Service) EnsureDefaultCannedResponses(ctx context.Context, workspaceID uuid.UUID, locale i18n.Locale) error {
	existing, err := s.q.ListCannedResponses(ctx, toPGUUID(workspaceID))
	if err == nil && len(existing) > 0 {
		return nil
	}
	defaults := []UpsertCannedResponseInput{
		{
			ShortCode: "7day",
			Title:     "七天无理由退换说明",
			Category:  "return",
			Content:   "您好，签收次日起 7 天内商品完好、防伪标未拆封支持七天无理由退换货。如已赠送运费险，退货签收后保险公司将自动赔付首重运费（最高 12 元）。",
		},
		{
			ShortCode: "refund-500",
			Title:     "超 500 元人工审批进度",
			Category:  "refund",
			Content:   "您好，您该笔退款金额超过 500 元自助门槛，已为您提交人工专员加急审核。审核通过后款项将在 1-3 个工作日内原路退回，请耐心稍候。",
		},
		{
			ShortCode: "shipping",
			Title:     "核实物流催派",
			Category:  "shipping",
			Content:   "您好，我已为您核实当前快递轨迹并联系承运网点优先催派，最新进展会在 2 小时内同步给您，请保持手机畅通。",
		},
		{
			ShortCode: "invoice",
			Title:     "电子普通发票开具指引",
			Category:  "invoice",
			Content:   "您好，请提供您的发票抬头、纳税人识别号（企业发票必填）以及接收邮箱，我确认后将尽快为您安排开具电子发票并发送至您的邮箱。",
		},
		{
			ShortCode: "apology",
			Title:     "诚挚致歉与优先跟进",
			Category:  "general",
			Content:   "非常抱歉给您带来不便！我已完整记录您的问题并升级优先处理，请您放心，我这边会全程跟进直到妥善解决。",
		},
	}
	if locale == i18n.LocaleEN {
		defaults = []UpsertCannedResponseInput{
			{
				ShortCode: "7day",
				Title:     "7-Day Return Policy",
				Category:  "return",
				Content:   "Hello! Items in unused condition with original packaging are eligible for a hassle-free return within 7 days of delivery. Let me know if you'd like me to start the return for you.",
			},
			{
				ShortCode: "refund-500",
				Title:     "High-Value Refund Review",
				Category:  "refund",
				Content:   "Thank you for waiting. Because this refund exceeds our instant self-service limit, it has been queued for specialist approval. Once approved, funds return to your original payment method in 1–3 business days.",
			},
			{
				ShortCode: "shipping",
				Title:     "Carrier Trace & Follow-Up",
				Category:  "shipping",
				Content:   "I have reviewed your tracking record and opened a priority trace with the carrier. I will follow up with an update as soon as the depot responds.",
			},
			{
				ShortCode: "invoice",
				Title:     "Electronic Invoice Request",
				Category:  "invoice",
				Content:   "I'd be happy to issue an electronic invoice. Please share your billing entity name, tax ID (if applicable), and email address.",
			},
			{
				ShortCode: "apology",
				Title:     "Apology & Priority Ownership",
				Category:  "general",
				Content:   "I sincerely apologize for the inconvenience. I have logged all details of your case and will personally follow up until this is fully resolved.",
			},
		}
	}
	for _, item := range defaults {
		_, _ = s.UpsertCannedResponse(ctx, workspaceID, item)
	}
	return nil
}

func (s *Service) ListCannedResponses(ctx context.Context, workspaceID uuid.UUID) ([]CannedResponse, error) {
	rows, err := s.q.ListCannedResponses(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list canned responses", err)
	}
	if len(rows) == 0 {
		_ = s.EnsureDefaultCannedResponses(ctx, workspaceID, i18n.LocaleZH)
		if seeded, sErr := s.q.ListCannedResponses(ctx, toPGUUID(workspaceID)); sErr == nil {
			rows = seeded
		}
	}
	out := make([]CannedResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, CannedResponse{
			ID:        fromPGUUID(r.ID),
			ShortCode: r.ShortCode,
			Title:     r.Title,
			Content:   r.Content,
			Category:  r.Category,
			UpdatedAt: r.UpdatedAt.Time,
		})
	}
	return out, nil
}

func (s *Service) UpsertCannedResponse(ctx context.Context, workspaceID uuid.UUID, in UpsertCannedResponseInput) (CannedResponse, error) {
	code := normalizeShortCode(in.ShortCode)
	if !shortCodeRe.MatchString(code) {
		return CannedResponse{}, apperror.BadRequest("invalid_short_code", "short_code must be 1-32 lowercase letters, numbers, '-' or '_'")
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return CannedResponse{}, apperror.BadRequest("empty_content", "canned response content is required")
	}
	title := cmp.Or(strings.TrimSpace(in.Title), code)
	cat := cmp.Or(strings.TrimSpace(in.Category), "general")

	r, err := s.q.UpsertCannedResponse(ctx, sqlc.UpsertCannedResponseParams{
		WorkspaceID: toPGUUID(workspaceID),
		ShortCode:   code,
		Title:       title,
		Content:     content,
		Category:    cat,
	})
	if err != nil {
		return CannedResponse{}, apperror.Internal("upsert canned response", err)
	}
	return CannedResponse{
		ID:        fromPGUUID(r.ID),
		ShortCode: r.ShortCode,
		Title:     r.Title,
		Content:   r.Content,
		Category:  r.Category,
		UpdatedAt: r.UpdatedAt.Time,
	}, nil
}

func (s *Service) DeleteCannedResponse(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := s.q.DeleteCannedResponse(ctx, sqlc.DeleteCannedResponseParams{
		ID:          toPGUUID(id),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete canned response", err)
	}
	if n == 0 {
		return apperror.NotFound("canned_response_not_found", "canned response not found")
	}
	return nil
}
