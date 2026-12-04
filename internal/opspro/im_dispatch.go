package opspro

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
)

type imDispatchQueries interface {
	GetConversationIMContext(ctx context.Context, arg sqlc.GetConversationIMContextParams) (sqlc.GetConversationIMContextRow, error)
	ListActiveChannelsByWorkspaceAndKinds(ctx context.Context, arg sqlc.ListActiveChannelsByWorkspaceAndKindsParams) ([]sqlc.Channel, error)
}

// IMDispatcher sends external IM handoff notifications & transfers to WeCom / WeCom KF / Feishu / Lark employees.
type IMDispatcher struct {
	queries    imDispatchQueries
	registry   *channel.Registry
	authSvc    *auth.Service
	deskAppURL string
}

// NewIMDispatcher constructs an IM employee notification dispatcher.
func NewIMDispatcher(queries *sqlc.Queries, registry *channel.Registry, authSvc *auth.Service, deskAppURL string) *IMDispatcher {
	return newIMDispatcherWithStore(queries, registry, authSvc, deskAppURL)
}

func newIMDispatcherWithStore(queries imDispatchQueries, registry *channel.Registry, authSvc *auth.Service, deskAppURL string) *IMDispatcher {
	if registry == nil {
		registry = channel.NewRegistry(nil)
	}
	return &IMDispatcher{
		queries:    queries,
		registry:   registry,
		authSvc:    authSvc,
		deskAppURL: strings.TrimRight(strings.TrimSpace(deskAppURL), "/"),
	}
}

// Dispatch routes an escalated or ACD-assigned conversation notification to the target employee's WeCom/Feishu account
// and performs WeCom KF servicer transfer when the customer originated from a WeCom KF channel.
func (d *IMDispatcher) Dispatch(ctx context.Context, evt IMDispatchEvent) {
	if d == nil || d.queries == nil {
		return
	}
	wecomUser := strings.TrimSpace(evt.WeComUserID)
	feishuOpenID := strings.TrimSpace(evt.FeishuOpenID)
	if wecomUser == "" && feishuOpenID == "" {
		return
	}

	wsPG := toPGUUID(evt.WorkspaceID)
	imCtx, ctxErr := d.queries.GetConversationIMContext(ctx, sqlc.GetConversationIMContextParams{
		ID:          toPGUUID(evt.ConversationID),
		WorkspaceID: wsPG,
	})

	channels, err := d.queries.ListActiveChannelsByWorkspaceAndKinds(ctx, sqlc.ListActiveChannelsByWorkspaceAndKindsParams{
		WorkspaceID: wsPG,
		Kinds:       []string{channel.TypeWeCom, channel.TypeWeComKF, channel.TypeFeishu, channel.TypeLark},
	})
	if err != nil {
		slog.Warn("im dispatch list workspace channels failed", "workspace_id", evt.WorkspaceID, "error", err)
		return
	}

	skillSlug := cmp.Or(strings.TrimSpace(evt.SkillGroupSlug), strings.TrimSpace(imCtx.SkillGroupSlug), "general")
	visitorLabel := "访客"
	if ctxErr == nil {
		visitorLabel = cmp.Or(strings.TrimSpace(imCtx.VisitorDisplayName), strings.TrimSpace(imCtx.VisitorExternalID), visitorLabel)
	}
	hint := strings.TrimSpace(evt.HintText)
	if len([]rune(hint)) > 160 {
		runes := []rune(hint)
		hint = string(runes[:160]) + "..."
	}
	deskURL := fmt.Sprintf("/desk?conversation=%s", evt.ConversationID.String())
	if d.deskAppURL != "" {
		deskURL = fmt.Sprintf("%s/desk?conversation=%s", d.deskAppURL, evt.ConversationID.String())
	}

	// 1. WeCom KF servicer live transfer when source conversation came from WeCom KF.
	if wecomUser != "" && ctxErr == nil && imCtx.SourceChannelKind == channel.TypeWeComKF && imCtx.ImExternalUserID != "" {
		if srcCfg, pErr := channel.ParseChannelConfig(imCtx.SourceChannelConfig); pErr == nil {
			if adapter, ok := d.registry.Get(channel.TypeWeComKF); ok {
				if wc, ok := adapter.(*channel.WeComAdapter); ok {
					if tErr := wc.TransferKFServicer(ctx, srcCfg, srcCfg.OpenKfID, imCtx.ImExternalUserID, wecomUser); tErr != nil {
						slog.Warn("wecom kf transfer servicer failed", "conversation_id", evt.ConversationID, "servicer", wecomUser, "error", tErr)
					} else {
						d.recordAudit(ctx, evt, "wecom_kf_transfer", wecomUser)
					}
				}
			}
		}
	}

	// 2. WeCom internal app DM notification (touser = employee userid).
	if wecomUser != "" {
		for _, ch := range channels {
			if ch.Kind != channel.TypeWeCom {
				continue
			}
			cfg, pErr := channel.ParseChannelConfig(ch.Config)
			if pErr != nil {
				continue
			}
			if (cfg.CorpID == "" || cfg.AppSecret == "") && cfg.AccessToken == "" {
				continue
			}
			adapter, ok := d.registry.Get(channel.TypeWeCom)
			if !ok {
				continue
			}
			summary := fmt.Sprintf("【Vera 新客服转接】\n技能组：%s\n访客：%s\n会话：%s",
				skillSlug, visitorLabel, evt.ConversationID.String())
			if hint != "" {
				summary += "\n摘要：" + hint
			}
			summary += "\n工作台处理：" + deskURL
			if sErr := adapter.Send(ctx, cfg, channel.OutboundMessage{
				ExternalUserID: wecomUser,
				Text:           summary,
			}); sErr != nil {
				slog.Warn("wecom employee dispatch failed", "conversation_id", evt.ConversationID, "wecom_userid", wecomUser, "error", sErr)
			} else {
				d.recordAudit(ctx, evt, "wecom_app_dm", wecomUser)
			}
			break
		}
	}

	// 3. Feishu / Lark interactive handoff card notification (open_id = employee open_id).
	if feishuOpenID != "" {
		for _, ch := range channels {
			if ch.Kind != channel.TypeFeishu && ch.Kind != channel.TypeLark {
				continue
			}
			cfg, pErr := channel.ParseChannelConfig(ch.Config)
			if pErr != nil {
				continue
			}
			if (cfg.AppID == "" || cfg.AppSecret == "") && cfg.AccessToken == "" {
				continue
			}
			adapter, ok := d.registry.Get(ch.Kind)
			if !ok {
				continue
			}
			fa, ok := adapter.(*channel.FeishuAdapter)
			if !ok {
				continue
			}
			mdContent := fmt.Sprintf("**技能组**：%s\n**访客**：%s\n**会话编号**：`%s`",
				skillSlug, visitorLabel, evt.ConversationID.String())
			if hint != "" {
				mdContent += "\n**问题描述**：" + hint
			}
			card := map[string]any{
				"config": map[string]any{
					"wide_screen_mode": true,
				},
				"header": map[string]any{
					"template": "blue",
					"title": map[string]any{
						"tag":     "plain_text",
						"content": "Vera 新人工转接通知",
					},
				},
				"elements": []any{
					map[string]any{
						"tag":     "markdown",
						"content": mdContent,
					},
					map[string]any{
						"tag": "action",
						"actions": []any{
							map[string]any{
								"tag": "button",
								"text": map[string]any{
									"tag":     "plain_text",
									"content": "前往 Vera 工作台处理",
								},
								"type": "primary",
								"url":  deskURL,
							},
						},
					},
				},
			}
			if sErr := fa.SendInteractiveCard(ctx, cfg, "open_id", feishuOpenID, card); sErr != nil {
				slog.Warn("feishu employee dispatch card failed", "conversation_id", evt.ConversationID, "feishu_open_id", feishuOpenID, "error", sErr)
			} else {
				d.recordAudit(ctx, evt, "feishu_card", feishuOpenID)
			}
			break
		}
	}
}

func (d *IMDispatcher) recordAudit(ctx context.Context, evt IMDispatchEvent, method, target string) {
	if d.authSvc == nil {
		return
	}
	_ = d.authSvc.RecordAudit(ctx, evt.WorkspaceID, "system", "im-dispatcher", "im.employee_dispatched", "conversation", evt.ConversationID.String(), map[string]any{
		"method":        method,
		"target":        target,
		"operator_id":   evt.OperatorID.String(),
		"operator_name": evt.OperatorName,
		"skill_group":   evt.SkillGroupSlug,
	})
}
