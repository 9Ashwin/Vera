package opspro

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
)

// VisitorInsight summarizes real-time visitor sentiment, estimated satisfaction, and primary intent.
type VisitorInsight struct {
	EmotionScore         int       `json:"emotion_score"`         // 1 (angry) .. 5 (delighted)
	SatisfactionEstimate int       `json:"satisfaction_estimate"` // 1 .. 5
	Intent               string    `json:"intent"`                // complaint | refund | shipping | invoice | purchase | inquiry
	Summary              string    `json:"summary"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// VisitorActivity records one pre-chat or in-session browsing/product event for CRM & AI context.
type VisitorActivity struct {
	ID        string         `json:"id"`
	EventType string         `json:"event_type"` // page_view | product_view | cart_issue | policy_view | custom
	Title     string         `json:"title"`
	PageURL   string         `json:"page_url"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// TrackActivityInput validates an incoming visitor browsing/product event from H5 or /widget.js.
type TrackActivityInput struct {
	EventType string         `json:"event_type"`
	Title     string         `json:"title"`
	PageURL   string         `json:"page_url"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// VisitorInsightsBundle combines live sentiment/intent insight and recent browsing activities for Desk CRM.
type VisitorInsightsBundle struct {
	Insight    *VisitorInsight   `json:"insight"`
	Activities []VisitorActivity `json:"activities"`
}

// AnalyzeVisitorTurn deterministically derives emotion score (1..5), satisfaction estimate (1..5),
// primary intent, and a concise operator-facing summary with zero extra LLM latency.
func AnalyzeVisitorTurn(text string) (emotionScore, satisfactionEst int, intent, summary string) {
	lower := strings.ToLower(strings.TrimSpace(text))
	emotionScore = 3
	satisfactionEst = 3
	intent = "inquiry"
	summary = "访客正在常规咨询中，情绪平稳。"

	// High-severity frustration / escalation signals
	if containsAnyKeyword(lower, "投诉", "12315", "消协", "垃圾", "骗子", "太差", "差评", "律师", "曝光", "angry", "terrible", "scam", "complaint", "worst", "lawsuit") {
		emotionScore = 1
		satisfactionEst = 1
		intent = "complaint"
		summary = "检测到强烈不满或投诉升级倾向，建议坐席优先安抚并跟进。"
		return
	}

	// Moderate frustration / damaged / stalled signals
	frustrated := containsAnyKeyword(lower, "破损", "碎了", "少件", "漏发", "发错", "滞留", "还没到", "太慢", "催", "一直没", "坏了", "damaged", "broken", "missing", "delayed", "stuck", "late")
	positive := containsAnyKeyword(lower, "谢谢", "感谢", "很好", "满意", "辛苦", "点赞", "解决了", "thank", "thanks", "great", "helpful", "awesome", "resolved")

	switch {
	case containsAnyKeyword(lower, "退款", "退货", "换货", "退钱", "运费险", "理赔", "refund", "return", "exchange", "claim"):
		intent = "refund"
		summary = "访客咨询售后退换货或理赔流程。"
	case containsAnyKeyword(lower, "物流", "快递", "单号", "发货", "派送", "签收", "到哪", "shipping", "tracking", "parcel", "delivery", "carrier"):
		intent = "shipping"
		summary = "访客关注订单物流进度与派送状态。"
	case containsAnyKeyword(lower, "发票", "开票", "抬头", "税号", "专票", "invoice", "receipt", "vat"):
		intent = "invoice"
		summary = "访客需要电子普通发票或增值税专票支持。"
	case containsAnyKeyword(lower, "买", "多少钱", "价格", "优惠", "推荐", "参数", "库存", "现货", "price", "buy", "discount", "stock", "recommend"):
		intent = "purchase"
		summary = "访客有售前咨询或购买意向。"
	}

	if frustrated {
		emotionScore = 2
		satisfactionEst = 2
		summary = "访客遇到物流延迟或商品异常，存在轻微焦躁，建议及时给出明确方案。"
	} else if positive {
		emotionScore = 5
		satisfactionEst = 5
		summary = "访客表达认可或感谢，当前互动体验积极。"
	}
	return
}

func containsAnyKeyword(lower string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// RecordVisitorInsightFromMessage analyzes a visitor turn and upserts the visitor's real-time insight snapshot.
func (s *Service) RecordVisitorInsightFromMessage(ctx context.Context, workspaceID, visitorID uuid.UUID, messageText string) {
	if strings.TrimSpace(messageText) == "" {
		return
	}
	emotion, sat, intent, summary := AnalyzeVisitorTurn(messageText)
	row, err := s.q.UpsertVisitorInsight(ctx, sqlc.UpsertVisitorInsightParams{
		WorkspaceID:          toPGUUID(workspaceID),
		VisitorID:            toPGUUID(visitorID),
		EmotionScore:         int32(emotion),
		SatisfactionEstimate: int32(sat),
		Intent:               intent,
		Summary:              summary,
	})
	if err != nil {
		return
	}
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{
			Type: "VISITOR_INSIGHT_UPDATED",
			Payload: map[string]any{
				"visitor_id":            visitorID.String(),
				"emotion_score":         row.EmotionScore,
				"satisfaction_estimate": row.SatisfactionEstimate,
				"intent":                row.Intent,
				"summary":               row.Summary,
			},
		})
	}
}

// TrackVisitorActivity persists a visitor browsing or storefront event and notifies the Operator Desk.
func (s *Service) TrackVisitorActivity(ctx context.Context, workspaceID, visitorID uuid.UUID, in TrackActivityInput) (VisitorActivity, error) {
	title := strings.TrimSpace(in.Title)
	pageURL := strings.TrimSpace(in.PageURL)
	if title == "" && pageURL == "" {
		return VisitorActivity{}, apperror.BadRequest("empty_activity", "title or page_url is required")
	}
	evtType := cmp.Or(strings.TrimSpace(in.EventType), "page_view")
	if len([]rune(title)) > 160 {
		title = string([]rune(title)[:160])
	}
	if len(pageURL) > 512 {
		pageURL = pageURL[:512]
	}
	metaJSON := []byte(`{}`)
	if len(in.Metadata) > 0 {
		if b, err := json.Marshal(in.Metadata); err == nil {
			metaJSON = b
		}
	}

	row, err := s.q.CreateVisitorActivity(ctx, sqlc.CreateVisitorActivityParams{
		WorkspaceID: toPGUUID(workspaceID),
		VisitorID:   toPGUUID(visitorID),
		EventType:   evtType,
		Title:       cmp.Or(title, pageURL),
		PageUrl:     pageURL,
		Metadata:    metaJSON,
	})
	if err != nil {
		return VisitorActivity{}, apperror.Internal("create visitor activity", err)
	}
	act := activityRowToDTO(row)
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{
			Type: "VISITOR_ACTIVITY",
			Payload: map[string]any{
				"visitor_id": visitorID.String(),
				"activity":   act,
			},
		})
	}
	return act, nil
}

// GetConversationInsights loads the visitor's real-time insight snapshot and recent browsing trail for convID.
func (s *Service) GetConversationInsights(ctx context.Context, workspaceID, convID uuid.UUID) (VisitorInsightsBundle, error) {
	conv, err := s.convSvc.Get(ctx, workspaceID, convID)
	if err != nil {
		return VisitorInsightsBundle{}, err
	}
	visitorID := uuid.UUID(conv.VisitorID.Bytes)
	return s.GetVisitorInsights(ctx, workspaceID, visitorID)
}

// GetVisitorInsights loads the insight snapshot and recent activities for visitorID.
func (s *Service) GetVisitorInsights(ctx context.Context, workspaceID, visitorID uuid.UUID) (VisitorInsightsBundle, error) {
	wsPG := toPGUUID(workspaceID)
	visPG := toPGUUID(visitorID)

	bundle := VisitorInsightsBundle{
		Activities: []VisitorActivity{},
	}
	if row, err := s.q.GetVisitorInsight(ctx, sqlc.GetVisitorInsightParams{
		WorkspaceID: wsPG,
		VisitorID:   visPG,
	}); err == nil {
		bundle.Insight = &VisitorInsight{
			EmotionScore:         int(row.EmotionScore),
			SatisfactionEstimate: int(row.SatisfactionEstimate),
			Intent:               row.Intent,
			Summary:              row.Summary,
			UpdatedAt:            row.UpdatedAt.Time,
		}
	}

	if acts, err := s.q.ListVisitorActivities(ctx, sqlc.ListVisitorActivitiesParams{
		WorkspaceID: wsPG,
		VisitorID:   visPG,
		Limit:       12,
	}); err == nil {
		for _, a := range acts {
			bundle.Activities = append(bundle.Activities, activityRowToDTO(a))
		}
	}
	return bundle, nil
}

// NewVisitorActivityContextProvider injects recent visitor storefront activities into AI turns when present.
func (s *Service) NewVisitorActivityContextProvider() assistant.ContextProvider {
	return func(ctx context.Context, _ string) (string, error) {
		tc, ok := assistant.TurnContextFrom(ctx)
		if !ok || s == nil || tc.WorkspaceID == uuid.Nil || tc.VisitorID == uuid.Nil {
			return "", nil
		}
		acts, err := s.q.ListVisitorActivities(ctx, sqlc.ListVisitorActivitiesParams{
			WorkspaceID: toPGUUID(tc.WorkspaceID),
			VisitorID:   toPGUUID(tc.VisitorID),
			Limit:       5,
		})
		if err != nil || len(acts) == 0 {
			return "", nil
		}
		var sb strings.Builder
		sb.WriteString("<visitor_recent_activity>\n")
		for _, a := range acts {
			if a.PageUrl != "" {
				fmt.Fprintf(&sb, "- [%s] %s (%s)\n", a.EventType, a.Title, a.PageUrl)
			} else {
				fmt.Fprintf(&sb, "- [%s] %s\n", a.EventType, a.Title)
			}
		}
		sb.WriteString("</visitor_recent_activity>")
		return sb.String(), nil
	}
}

func activityRowToDTO(a sqlc.VisitorActivity) VisitorActivity {
	var meta map[string]any
	if len(a.Metadata) > 0 {
		_ = json.Unmarshal(a.Metadata, &meta)
	}
	return VisitorActivity{
		ID:        fromPGUUID(a.ID),
		EventType: a.EventType,
		Title:     a.Title,
		PageURL:   a.PageUrl,
		Metadata:  meta,
		CreatedAt: a.CreatedAt.Time,
	}
}
