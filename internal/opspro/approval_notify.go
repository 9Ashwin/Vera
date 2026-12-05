package opspro

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

var (
	feishuSafeIDTokenRegexp = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	feishuNotifyTimeZone    = time.FixedZone("CST", 8*3600)
)

// ApprovalNotifyEvent carries operator approval lifecycle data forwarded to external IM channels.
type ApprovalNotifyEvent struct {
	EventType       string // "created" | "decided"
	WorkspaceID     uuid.UUID
	ConversationID  uuid.UUID
	ApprovalID      uuid.UUID
	ToolName        string
	Summary         string
	OrderID         string
	Reason          string
	AmountCNY       float64
	BuyerExternalID string
	Status          string // "pending" | "approved" | "rejected"
	ExecutionStatus string // "" | "succeeded" | "failed" | "uncertain"
	ErrorMessage    string
	ActorName       string
	ActorID         string
	DecisionNote    string
	ExpiresAt       *time.Time
}

type feishuApprovalNotifyConfig struct {
	WebhookURL    string
	WebhookSecret string
	ChatID        string
	NotifyOpenIDs []string
	MentionIDs    []string
}

func (c feishuApprovalNotifyConfig) hasAnyTarget() bool {
	return c.WebhookURL != "" || c.ChatID != "" || len(c.NotifyOpenIDs) > 0
}

// NotifyApproval broadcasts operator approval creation and decision cards to all configured
// active Feishu / Lark channels in the workspace (group webhook, app bot chat_id, and direct open_id DM).
func (d *IMDispatcher) NotifyApproval(ctx context.Context, ev ApprovalNotifyEvent) {
	if d == nil || d.queries == nil || d.registry == nil || ev.WorkspaceID == uuid.Nil {
		return
	}
	channels, err := d.queries.ListActiveChannelsByWorkspaceAndKinds(ctx, sqlc.ListActiveChannelsByWorkspaceAndKindsParams{
		WorkspaceID: toPGUUID(ev.WorkspaceID),
		Kinds:       []string{channel.TypeFeishu, channel.TypeLark},
	})
	if err != nil || len(channels) == 0 {
		return
	}

	visitorName := strings.TrimSpace(ev.BuyerExternalID)
	if ev.ConversationID != uuid.Nil {
		if imCtx, err := d.queries.GetConversationIMContext(ctx, sqlc.GetConversationIMContextParams{
			ID:          toPGUUID(ev.ConversationID),
			WorkspaceID: toPGUUID(ev.WorkspaceID),
		}); err == nil {
			visitorName = cmp.Or(strings.TrimSpace(imCtx.VisitorDisplayName), visitorName)
		}
	}

	for _, ch := range channels {
		cfg, pErr := channel.ParseChannelConfig(ch.Config)
		if pErr != nil {
			continue
		}
		notifyCfg := parseFeishuApprovalNotifyConfig(cfg.Extra)
		if !notifyCfg.hasAnyTarget() {
			continue
		}
		adapter := d.resolveFeishuAdapter(ch.Kind)
		if adapter == nil {
			continue
		}
		delivered, sendErr := d.deliverFeishuApprovalToChannel(ctx, adapter, cfg, notifyCfg, ev, visitorName)
		if sendErr != nil {
			slog.Warn("feishu approval notify partial failure",
				"workspace_id", ev.WorkspaceID.String(),
				"approval_id", ev.ApprovalID.String(),
				"channel_id", ch.ID.String(),
				"error", sendErr,
			)
		}
		if len(delivered) > 0 {
			d.recordApprovalAudit(ctx, ev, "im.approval_notified", map[string]any{
				"channel_id":      ch.ID.String(),
				"channel_kind":    ch.Kind,
				"event_type":      ev.EventType,
				"status":          ev.Status,
				"execution":       ev.ExecutionStatus,
				"targets":         delivered,
				"conversation_id": ev.ConversationID.String(),
			})
		}
	}
}

// SendTestApprovalCard sends a sample pending approval card synchronously to verify a Feishu / Lark
// channel's configured webhook, group chat_id, and/or personal open_id DM targets.
func (d *IMDispatcher) SendTestApprovalCard(ctx context.Context, ch sqlc.Channel, actorName string) error {
	if ch.Kind != channel.TypeFeishu && ch.Kind != channel.TypeLark {
		return apperror.BadRequest("unsupported_channel", "仅飞书 / Lark 渠道支持发送测试审批通知卡")
	}
	if d == nil || d.registry == nil {
		return apperror.Internal("approval_notifier_unconfigured", errors.New("im dispatcher is not configured"))
	}
	cfg, err := channel.ParseChannelConfig(ch.Config)
	if err != nil {
		return apperror.BadRequest("invalid_channel_config", "渠道配置格式无效")
	}
	notifyCfg := parseFeishuApprovalNotifyConfig(cfg.Extra)
	if !notifyCfg.hasAnyTarget() {
		return apperror.BadRequest("missing_approval_notify_target", "请先填写飞书个人 OpenID、通知群 Chat ID 或群机器人 Webhook 地址并保存")
	}
	if (notifyCfg.ChatID != "" || len(notifyCfg.NotifyOpenIDs) > 0) &&
		(strings.TrimSpace(cfg.AppID) == "" || strings.TrimSpace(cfg.AppSecret) == "") &&
		strings.TrimSpace(cfg.AccessToken) == "" {
		return apperror.BadRequest("missing_feishu_app_credentials", "推送个人私聊或群 Chat ID 需先配置飞书自建应用的 App ID 与 App Secret")
	}
	adapter := d.resolveFeishuAdapter(ch.Kind)
	if adapter == nil {
		return apperror.Internal("missing_feishu_adapter", errors.New("feishu adapter not registered"))
	}

	expiresAt := time.Now().UTC().Add(60 * time.Minute)
	ev := ApprovalNotifyEvent{
		EventType:       "created",
		WorkspaceID:     uuid.UUID(ch.WorkspaceID.Bytes),
		ToolName:        "create_refund",
		Summary:         "测试审批通知（>¥500 退款复核演练 · 非真实订单）",
		OrderID:         "ORD-TEST-1001",
		Reason:          fmt.Sprintf("渠道设置页手动触发审批通知测试（操作人：%s，未产生真实退款单）", cmp.Or(strings.TrimSpace(actorName), "管理员")),
		AmountCNY:       699.00,
		BuyerExternalID: "demo-visitor",
		Status:          "pending",
		ExpiresAt:       &expiresAt,
	}

	delivered, sendErr := d.deliverFeishuApprovalToChannel(ctx, adapter, cfg, notifyCfg, ev, "测试访客")
	if sendErr != nil {
		return apperror.BadRequest("approval_notify_failed", "测试审批卡发送失败："+sendErr.Error())
	}
	d.recordApprovalAudit(ctx, ev, "im.approval_test_sent", map[string]any{
		"channel_id":   ch.ID.String(),
		"channel_kind": ch.Kind,
		"actor_name":   actorName,
		"targets":      delivered,
	})
	return nil
}

func (d *IMDispatcher) resolveFeishuAdapter(kind string) *channel.FeishuAdapter {
	if a, ok := d.registry.Get(kind); ok {
		if fa, ok := a.(*channel.FeishuAdapter); ok {
			return fa
		}
	}
	if a, ok := d.registry.Get(channel.TypeFeishu); ok {
		if fa, ok := a.(*channel.FeishuAdapter); ok {
			return fa
		}
	}
	return nil
}

func (d *IMDispatcher) deliverFeishuApprovalToChannel(
	ctx context.Context,
	adapter *channel.FeishuAdapter,
	cfg channel.ChannelConfig,
	notifyCfg feishuApprovalNotifyConfig,
	ev ApprovalNotifyEvent,
	visitorName string,
) ([]string, error) {
	var delivered []string
	var errs []error

	if notifyCfg.WebhookURL != "" || notifyCfg.ChatID != "" {
		var mentions []string
		if ev.EventType == "created" {
			mentions = notifyCfg.MentionIDs
		}
		if notifyCfg.WebhookURL != "" {
			webhookCard := buildFeishuApprovalCard(ev, d.deskAppURL, mentions, visitorName, false)
			if err := adapter.SendWebhookCard(ctx, notifyCfg.WebhookURL, notifyCfg.WebhookSecret, webhookCard); err != nil {
				errs = append(errs, fmt.Errorf("webhook: %w", err))
			} else {
				delivered = append(delivered, "webhook")
			}
		}
		if notifyCfg.ChatID != "" {
			chatCard := buildFeishuApprovalCard(ev, d.deskAppURL, mentions, visitorName, true)
			if err := adapter.SendInteractiveCard(ctx, cfg, "chat_id", notifyCfg.ChatID, chatCard); err != nil {
				errs = append(errs, fmt.Errorf("chat(%s): %w", notifyCfg.ChatID, err))
			} else {
				delivered = append(delivered, "chat:"+notifyCfg.ChatID)
			}
		}
	}

	if len(notifyCfg.NotifyOpenIDs) > 0 {
		// Direct 1-on-1 DMs already target the individual recipient and do not need @mentions.
		dmCard := buildFeishuApprovalCard(ev, d.deskAppURL, nil, visitorName, true)
		for _, openID := range notifyCfg.NotifyOpenIDs {
			if err := adapter.SendInteractiveCard(ctx, cfg, "open_id", openID, dmCard); err != nil {
				errs = append(errs, fmt.Errorf("dm(%s): %w", openID, err))
			} else {
				delivered = append(delivered, "dm:"+openID)
			}
		}
	}

	return delivered, errors.Join(errs...)
}

func (d *IMDispatcher) recordApprovalAudit(ctx context.Context, ev ApprovalNotifyEvent, action string, meta map[string]any) {
	if d.authSvc == nil || ev.WorkspaceID == uuid.Nil {
		return
	}
	resID := "test"
	if ev.ApprovalID != uuid.Nil {
		resID = ev.ApprovalID.String()
	}
	actorID := cmp.Or(strings.TrimSpace(ev.ActorID), "system")
	_ = d.authSvc.RecordAudit(ctx, ev.WorkspaceID, "system", actorID, action, "approval", resID, meta)
}

func buildFeishuApprovalCard(ev ApprovalNotifyEvent, deskAppURL string, mentionIDs []string, visitorName string, interactive bool) map[string]any {
	template, headerTitle := approvalCardHeader(ev)

	var lines []string
	if summary := strings.TrimSpace(ev.Summary); summary != "" {
		lines = append(lines, "**摘要**："+summary)
	}
	if ev.ToolName != "" {
		lines = append(lines, "**操作类型**："+approvalToolLabel(ev.ToolName))
	}
	if orderID := strings.TrimSpace(ev.OrderID); orderID != "" {
		lines = append(lines, "**关联订单**：`"+orderID+"`")
	}
	if ev.AmountCNY > 0 {
		lines = append(lines, fmt.Sprintf("**涉及金额**：¥%.2f", ev.AmountCNY))
	}
	if reason := strings.TrimSpace(ev.Reason); reason != "" {
		lines = append(lines, "**申请原因**："+reason)
	}
	if visitor := cmp.Or(strings.TrimSpace(visitorName), strings.TrimSpace(ev.BuyerExternalID)); visitor != "" {
		lines = append(lines, "**客户信息**："+visitor)
	}
	if ev.ExpiresAt != nil && !ev.ExpiresAt.IsZero() {
		lines = append(lines, "**审批有效期至**："+ev.ExpiresAt.In(feishuNotifyTimeZone).Format("2006-01-02 15:04 (UTC+8)"))
	}
	if ev.ApprovalID != uuid.Nil {
		lines = append(lines, "**审批单号**：`"+ev.ApprovalID.String()+"`")
	} else {
		lines = append(lines, "**审批单号**：`TEST-PREVIEW`")
	}

	if ev.EventType == "decided" {
		lines = append(lines, "**审批结论**："+approvalOutcomeLabel(ev))
		if actor := cmp.Or(strings.TrimSpace(ev.ActorName), strings.TrimSpace(ev.ActorID)); actor != "" {
			lines = append(lines, "**处理人**："+actor)
		}
		if note := strings.TrimSpace(ev.DecisionNote); note != "" {
			lines = append(lines, "**处理备注**："+note)
		}
		if errMsg := strings.TrimSpace(ev.ErrorMessage); errMsg != "" {
			lines = append(lines, "**异常详情**："+errMsg)
		}
	} else if len(mentionIDs) > 0 {
		atTags := make([]string, 0, len(mentionIDs))
		for _, id := range mentionIDs {
			atTags = append(atTags, fmt.Sprintf("<at id=%s></at>", id))
		}
		lines = append(lines, "**审批提醒**："+strings.Join(atTags, " "))
	}

	elements := []any{
		map[string]any{
			"tag": "div",
			"text": map[string]any{
				"tag":     "lark_md",
				"content": strings.Join(lines, "\n"),
			},
		},
	}

	var actions []any
	if interactive && ev.EventType == "created" {
		if ev.ApprovalID != uuid.Nil {
			actions = append(actions,
				feishuInteractiveButton(
					"✅ 批准并执行",
					"primary",
					map[string]any{
						"vera_action":  "approval_decide",
						"approval_id":  ev.ApprovalID.String(),
						"workspace_id": ev.WorkspaceID.String(),
						"decision":     "approve",
					},
					"确认批准并执行？",
					"确认后将立即执行该笔售后写操作（如发起退款），请核对订单号与金额。",
				),
				feishuInteractiveButton(
					"❌ 驳回申请",
					"danger",
					map[string]any{
						"vera_action":  "approval_decide",
						"approval_id":  ev.ApprovalID.String(),
						"workspace_id": ev.WorkspaceID.String(),
						"decision":     "reject",
					},
					"确认驳回该审批？",
					"驳回后本次操作将被取消并同步通知访客。",
				),
			)
		} else {
			actions = append(actions,
				feishuInteractiveButton(
					"✅ 批准并执行（演练）",
					"primary",
					map[string]any{
						"vera_action":  "approval_test_decide",
						"workspace_id": ev.WorkspaceID.String(),
						"decision":     "approve",
					},
					"确认执行演练批准？",
					"当前为测试演练卡片，点击后仅验证长连接回调与权限校验，不会产生真实退款单。",
				),
				feishuInteractiveButton(
					"❌ 驳回（演练）",
					"danger",
					map[string]any{
						"vera_action":  "approval_test_decide",
						"workspace_id": ev.WorkspaceID.String(),
						"decision":     "reject",
					},
					"确认执行演练驳回？",
					"当前为测试演练卡片，点击后将演示原地刷新卡片为已驳回状态。",
				),
			)
		}
	}

	baseURL := strings.TrimRight(strings.TrimSpace(deskAppURL), "/")
	if baseURL != "" {
		deskBtnType := "primary"
		if len(actions) > 0 {
			deskBtnType = "default"
		}
		actions = append(actions, map[string]any{
			"tag": "button",
			"text": map[string]any{
				"tag":     "plain_text",
				"content": "前往审批台处理",
			},
			"type": deskBtnType,
			"url":  baseURL + "/desk/approvals",
		})
		if ev.ConversationID != uuid.Nil {
			actions = append(actions, map[string]any{
				"tag": "button",
				"text": map[string]any{
					"tag":     "plain_text",
					"content": "查看原会话",
				},
				"type": "default",
				"url":  baseURL + "/desk?conversation=" + ev.ConversationID.String(),
			})
		}
	}
	if len(actions) > 0 {
		elements = append(elements,
			map[string]any{"tag": "hr"},
			map[string]any{
				"tag":     "action",
				"actions": actions,
			},
		)
	}

	return map[string]any{
		"config": map[string]any{
			"wide_screen_mode": true,
			"enable_forward":   true,
		},
		"header": map[string]any{
			"template": template,
			"title": map[string]any{
				"tag":     "plain_text",
				"content": headerTitle,
			},
		},
		"elements": elements,
	}
}

func feishuInteractiveButton(label, btnType string, value map[string]any, confirmTitle, confirmText string) map[string]any {
	return map[string]any{
		"tag": "button",
		"text": map[string]any{
			"tag":     "plain_text",
			"content": label,
		},
		"type":  btnType,
		"value": value,
		"confirm": map[string]any{
			"title": map[string]any{
				"tag":     "plain_text",
				"content": confirmTitle,
			},
			"text": map[string]any{
				"tag":     "plain_text",
				"content": confirmText,
			},
		},
	}
}

func approvalCardHeader(ev ApprovalNotifyEvent) (template, title string) {
	if ev.EventType != "decided" {
		return "orange", "🔔 待人工审批 · Vera"
	}
	if ev.Status == "expired" {
		return "grey", "⏱ 审批已超时过期 · Vera"
	}
	if ev.Status == "rejected" {
		return "grey", "❌ 审批已驳回 · Vera"
	}
	switch ev.ExecutionStatus {
	case "succeeded":
		return "green", "✅ 审批已通过并执行成功 · Vera"
	case "uncertain":
		return "red", "⚠️ 审批已通过但上游超时待核对 · Vera"
	case "failed":
		return "red", "⚠️ 审批已通过但执行失败 · Vera"
	default:
		return "blue", "ℹ️ 审批状态更新 · Vera"
	}
}

func approvalToolLabel(toolName string) string {
	switch strings.TrimSpace(toolName) {
	case "create_refund":
		return "退款申请"
	case "create_return":
		return "退货申请"
	case "request_invoice":
		return "电子发票开具申请"
	case "red_flush_invoice":
		return "电子发票红冲重开申请"
	default:
		clean := strings.ReplaceAll(strings.TrimSpace(toolName), "_", " ")
		if clean == "" {
			return "业务审批"
		}
		return clean
	}
}

func approvalOutcomeLabel(ev ApprovalNotifyEvent) string {
	if ev.Status == "expired" {
		return "已超时过期"
	}
	if ev.Status == "rejected" {
		return "已驳回"
	}
	switch ev.ExecutionStatus {
	case "succeeded":
		return "已批准并完成上游执行"
	case "uncertain":
		return "已批准，但上游超时未确认（已转人工核对，禁止自动重试）"
	case "failed":
		return "已批准，但上游执行失败（可在审批台重试执行）"
	default:
		return cmp.Or(strings.TrimSpace(ev.Status), "已更新")
	}
}

func parseFeishuApprovalNotifyConfig(extra map[string]any) feishuApprovalNotifyConfig {
	if len(extra) == 0 {
		return feishuApprovalNotifyConfig{}
	}
	return feishuApprovalNotifyConfig{
		WebhookURL:    stringExtra(extra, "approval_webhook_url"),
		WebhookSecret: stringExtra(extra, "approval_webhook_secret"),
		ChatID:        stringExtra(extra, "approval_chat_id"),
		NotifyOpenIDs: parseSafeFeishuIDList(extra["approval_notify_open_ids"], false),
		MentionIDs:    parseSafeFeishuIDList(extra["approval_mention_open_ids"], true),
	}
}

func stringExtra(extra map[string]any, key string) string {
	v, ok := extra[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func parseSafeFeishuIDList(raw any, allowAll bool) []string {
	var candidates []string
	switch v := raw.(type) {
	case string:
		replacer := strings.NewReplacer(",", " ", "，", " ", ";", " ", "；", " ", "\n", " ", "\t", " ")
		candidates = strings.Fields(replacer.Replace(v))
	case []string:
		candidates = v
	case []any:
		candidates = make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				candidates = append(candidates, s)
			}
		}
	default:
		return nil
	}

	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, rawID := range candidates {
		id := strings.TrimPrefix(strings.TrimSpace(rawID), "@")
		id = strings.TrimSpace(id)
		if id == "" || !feishuSafeIDTokenRegexp.MatchString(id) {
			continue
		}
		if strings.EqualFold(id, "all") {
			if !allowAll {
				continue
			}
			id = "all"
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
