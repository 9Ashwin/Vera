package opspro

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/i18n"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
)

// MacroAction is one declarative step inside a one-click Desk Macro.
type MacroAction struct {
	Type  string            `json:"type"`            // assign_skill_group | add_tag | send_reply | create_ticket | resolve_conversation | return_to_ai
	Value string            `json:"value,omitempty"` // skill slug, tag name, reply text, or ticket title
	Meta  map[string]string `json:"meta,omitempty"`  // optional category/priority/visibility/description
}

// DeskMacro represents a workspace-scoped reusable action sequence executable in one click from Desk.
type DeskMacro struct {
	ID          string        `json:"id"`
	Slug        string        `json:"slug"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Actions     []MacroAction `json:"actions"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// UpsertMacroInput validates and persists a Desk Macro.
type UpsertMacroInput struct {
	Slug        string        `json:"slug"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Actions     []MacroAction `json:"actions"`
}

// MacroExecutionResult reports the exact ordered steps executed by a Desk Macro.
type MacroExecutionResult struct {
	MacroID        string   `json:"macro_id"`
	MacroSlug      string   `json:"macro_slug"`
	MacroName      string   `json:"macro_name"`
	ConversationID string   `json:"conversation_id"`
	ExecutedSteps  []string `json:"executed_steps"`
	CreatedTicket  string   `json:"created_ticket_id,omitempty"`
	Tags           []string `json:"tags,omitempty"`
}

var macroSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

var supportedMacroActionTypes = map[string]bool{
	"assign_skill_group":   true,
	"add_tag":              true,
	"send_reply":           true,
	"create_ticket":        true,
	"resolve_conversation": true,
	"return_to_ai":         true,
}

func normalizeMacroSlug(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateMacroActions checks that actions are non-empty, bounded, and use supported types with required values.
func ValidateMacroActions(actions []MacroAction) error {
	if len(actions) == 0 {
		return apperror.BadRequest("empty_actions", "macro must include at least one action")
	}
	if len(actions) > 10 {
		return apperror.BadRequest("too_many_actions", "macro may include at most 10 actions")
	}
	for i, a := range actions {
		kind := strings.TrimSpace(a.Type)
		if !supportedMacroActionTypes[kind] {
			return apperror.BadRequest("invalid_action_type", fmt.Sprintf("unsupported macro action type at index %d: %s", i, kind))
		}
		switch kind {
		case "assign_skill_group", "add_tag", "send_reply":
			if strings.TrimSpace(a.Value) == "" {
				return apperror.BadRequest("missing_action_value", fmt.Sprintf("macro action %s at index %d requires a value", kind, i))
			}
		}
	}
	return nil
}

// EnsureDefaultMacros seeds 3 practical bilingual Desk Macros idempotently per workspace.
func (s *Service) EnsureDefaultMacros(ctx context.Context, workspaceID uuid.UUID, locale i18n.Locale) error {
	existing, err := s.q.ListDeskMacros(ctx, toPGUUID(workspaceID))
	if err == nil && len(existing) > 0 {
		return nil
	}

	defaults := []UpsertMacroInput{
		{
			Slug:        "damaged-escalation",
			Name:        "破损理赔一键加急",
			Description: "转售后专席 + 打「破损理赔」标签 + 自动创建高优工单 + 发送安抚回复",
			Actions: []MacroAction{
				{Type: "assign_skill_group", Value: "after_sales"},
				{Type: "add_tag", Value: "damaged-claim"},
				{Type: "create_ticket", Value: "商品破损理赔加急核查", Meta: map[string]string{"category": "refund", "priority": "urgent"}},
				{Type: "send_reply", Value: "非常抱歉让您收到破损商品！我已为您升级售后专员加急建单处理，核实照片凭证后将优先安排补发或全额退款。", Meta: map[string]string{"visibility": "public"}},
			},
		},
		{
			Slug:        "shipping-trace",
			Name:        "物流异常催派跟进",
			Description: "转售后专席 + 打「物流催派」标签 + 通知客户正在联系网点核查",
			Actions: []MacroAction{
				{Type: "assign_skill_group", Value: "after_sales"},
				{Type: "add_tag", Value: "shipping-trace"},
				{Type: "send_reply", Value: "您好，我已为您登记物流异常催派并联系承运网点优先核实轨迹，有最新进展会第一时间同步您。", Meta: map[string]string{"visibility": "public"}},
			},
		},
		{
			Slug:        "resolved-close",
			Name:        "礼貌致谢并结单",
			Description: "打「已解决」标签 + 发送结单致谢 + 标记会话已解决",
			Actions: []MacroAction{
				{Type: "add_tag", Value: "resolved"},
				{Type: "send_reply", Value: "很高兴为您解决本次问题！如后续还有任何需要协助的地方，欢迎随时再次联系我们，祝您生活愉快。", Meta: map[string]string{"visibility": "public"}},
				{Type: "resolve_conversation"},
			},
		},
	}

	if locale == i18n.LocaleEN {
		defaults = []UpsertMacroInput{
			{
				Slug:        "damaged-escalation",
				Name:        "Damaged Parcel Escalation",
				Description: "Route to After-Sales + tag damaged-claim + open urgent ticket + send apology",
				Actions: []MacroAction{
					{Type: "assign_skill_group", Value: "after_sales"},
					{Type: "add_tag", Value: "damaged-claim"},
					{Type: "create_ticket", Value: "Urgent damaged parcel claim review", Meta: map[string]string{"category": "refund", "priority": "urgent"}},
					{Type: "send_reply", Value: "I sincerely apologize for the damaged parcel. I have routed your case to our after-sales specialists and opened a priority claim ticket so we can arrange a replacement or full refund promptly.", Meta: map[string]string{"visibility": "public"}},
				},
			},
			{
				Slug:        "shipping-trace",
				Name:        "Carrier Trace Follow-Up",
				Description: "Route to After-Sales + tag shipping-trace + notify visitor of carrier trace",
				Actions: []MacroAction{
					{Type: "assign_skill_group", Value: "after_sales"},
					{Type: "add_tag", Value: "shipping-trace"},
					{Type: "send_reply", Value: "I have opened a priority carrier trace for your shipment and tagged your conversation for proactive follow-up. We will update you as soon as the depot responds.", Meta: map[string]string{"visibility": "public"}},
				},
			},
			{
				Slug:        "resolved-close",
				Name:        "Polite Resolve & Close",
				Description: "Tag resolved + send closing note + mark conversation resolved",
				Actions: []MacroAction{
					{Type: "add_tag", Value: "resolved"},
					{Type: "send_reply", Value: "I'm glad we could resolve this for you! Please reach out anytime if there is anything else we can help with.", Meta: map[string]string{"visibility": "public"}},
					{Type: "resolve_conversation"},
				},
			},
		}
	}

	for _, item := range defaults {
		_, _ = s.UpsertMacro(ctx, workspaceID, item)
	}
	return nil
}

func (s *Service) ListMacros(ctx context.Context, workspaceID uuid.UUID) ([]DeskMacro, error) {
	rows, err := s.q.ListDeskMacros(ctx, toPGUUID(workspaceID))
	if err != nil {
		return nil, apperror.Internal("list desk macros", err)
	}
	if len(rows) == 0 {
		_ = s.EnsureDefaultMacros(ctx, workspaceID, i18n.LocaleZH)
		if seeded, sErr := s.q.ListDeskMacros(ctx, toPGUUID(workspaceID)); sErr == nil {
			rows = seeded
		}
	}
	out := make([]DeskMacro, 0, len(rows))
	for _, r := range rows {
		out = append(out, macroRowToDTO(r))
	}
	return out, nil
}

func (s *Service) UpsertMacro(ctx context.Context, workspaceID uuid.UUID, in UpsertMacroInput) (DeskMacro, error) {
	slug := normalizeMacroSlug(in.Slug)
	if !macroSlugRe.MatchString(slug) {
		return DeskMacro{}, apperror.BadRequest("invalid_slug", "macro slug must be 1-48 lowercase letters, numbers, '-' or '_'")
	}
	name := cmp.Or(strings.TrimSpace(in.Name), slug)
	if err := ValidateMacroActions(in.Actions); err != nil {
		return DeskMacro{}, err
	}
	actionsJSON, err := json.Marshal(in.Actions)
	if err != nil {
		return DeskMacro{}, apperror.Internal("marshal macro actions", err)
	}
	row, err := s.q.UpsertDeskMacro(ctx, sqlc.UpsertDeskMacroParams{
		WorkspaceID: toPGUUID(workspaceID),
		Slug:        slug,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		Actions:     actionsJSON,
	})
	if err != nil {
		return DeskMacro{}, apperror.Internal("upsert desk macro", err)
	}
	return macroRowToDTO(row), nil
}

func (s *Service) DeleteMacro(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := s.q.DeleteDeskMacro(ctx, sqlc.DeleteDeskMacroParams{
		ID:          toPGUUID(id),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		return apperror.Internal("delete desk macro", err)
	}
	if n == 0 {
		return apperror.NotFound("macro_not_found", "macro not found")
	}
	return nil
}

// ExecuteMacro executes an ordered sequence of Desk Macro actions against convID, records an audit log, and publishes a live event.
func (s *Service) ExecuteMacro(ctx context.Context, actor auth.Principal, convID, macroID uuid.UUID) (MacroExecutionResult, error) {
	macroRow, err := s.q.GetDeskMacroByID(ctx, sqlc.GetDeskMacroByIDParams{
		ID:          toPGUUID(macroID),
		WorkspaceID: toPGUUID(actor.WorkspaceID),
	})
	if err != nil {
		return MacroExecutionResult{}, apperror.NotFound("macro_not_found", "macro not found")
	}
	conv, err := s.convSvc.Get(ctx, actor.WorkspaceID, convID)
	if err != nil {
		return MacroExecutionResult{}, err
	}

	macro := macroRowToDTO(macroRow)
	res := MacroExecutionResult{
		MacroID:        macro.ID,
		MacroSlug:      macro.Slug,
		MacroName:      macro.Name,
		ConversationID: convID.String(),
		ExecutedSteps:  make([]string, 0, len(macro.Actions)),
		Tags:           append([]string(nil), conv.Tags...),
	}

	for _, action := range macro.Actions {
		switch strings.TrimSpace(action.Type) {
		case "assign_skill_group":
			slug := strings.TrimSpace(action.Value)
			if slug != "" {
				if err := s.AssignConversationSkillGroup(ctx, actor.WorkspaceID, convID, slug); err != nil {
					return MacroExecutionResult{}, err
				}
				res.ExecutedSteps = append(res.ExecutedSteps, "assign_skill_group:"+slug)
			}

		case "add_tag":
			tag := strings.TrimSpace(action.Value)
			if tag != "" {
				row, err := s.q.AddConversationTag(ctx, sqlc.AddConversationTagParams{
					ID:          toPGUUID(convID),
					WorkspaceID: toPGUUID(actor.WorkspaceID),
					Column3:     tag,
				})
				if err != nil {
					return MacroExecutionResult{}, apperror.Internal("add conversation tag", err)
				}
				res.Tags = row.Tags
				res.ExecutedSteps = append(res.ExecutedSteps, "add_tag:"+tag)
			}

		case "send_reply":
			content := strings.TrimSpace(action.Value)
			if content == "" {
				continue
			}
			vis := "public"
			if action.Meta != nil && strings.TrimSpace(action.Meta["visibility"]) == "internal" {
				vis = "internal"
			}
			meta := map[string]any{
				"visibility": vis,
				"macro_slug": macro.Slug,
			}
			msg, err := s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "operator", actor.SubjectID.String(), content, meta)
			if err != nil {
				return MacroExecutionResult{}, err
			}
			if s.broker != nil && vis == "public" {
				_ = s.broker.PublishConversation(ctx, convID, realtime.Event{
					Type: "OPERATOR_MESSAGE",
					Payload: map[string]any{
						"message_id": fromPGUUID(msg.ID),
						"content":    msg.Content,
						"sender_id":  actor.SubjectID.String(),
						"created_at": msg.CreatedAt.Time,
					},
				})
			}
			res.ExecutedSteps = append(res.ExecutedSteps, "send_reply:"+vis)

		case "create_ticket":
			if s.ticketSvc == nil {
				continue
			}
			title := cmp.Or(strings.TrimSpace(action.Value), fmt.Sprintf("宏工单：%s", macro.Name))
			category := "general"
			priority := "normal"
			desc := fmt.Sprintf("由坐席 %s 执行一键宏「%s」自动创建。", cmp.Or(actor.Name, actor.Email, "operator"), macro.Name)
			if action.Meta != nil {
				category = cmp.Or(strings.TrimSpace(action.Meta["category"]), category)
				priority = cmp.Or(strings.TrimSpace(action.Meta["priority"]), priority)
				desc = cmp.Or(strings.TrimSpace(action.Meta["description"]), desc)
			}
			var visID *uuid.UUID
			if conv.VisitorID.Valid {
				v := uuid.UUID(conv.VisitorID.Bytes)
				visID = &v
			}
			created, err := s.ticketSvc.Create(ctx, ticket.CreateInput{
				WorkspaceID:         actor.WorkspaceID,
				ConversationID:      &convID,
				VisitorID:           visID,
				Title:               title,
				Description:         desc,
				Category:            category,
				Priority:            priority,
				CreatedByOperatorID: &actor.SubjectID,
			})
			if err != nil {
				return MacroExecutionResult{}, err
			}
			res.CreatedTicket = fromPGUUID(created.ID)
			res.ExecutedSteps = append(res.ExecutedSteps, "create_ticket:"+res.CreatedTicket)

		case "resolve_conversation":
			if _, err := s.convSvc.UpdateStatus(ctx, actor.WorkspaceID, convID, conversation.StatusResolved, &actor.SubjectID); err != nil {
				return MacroExecutionResult{}, err
			}
			_, _ = s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "system", "system", "人工坐席已通过一键宏标记本会话为已解决。", map[string]any{"macro_slug": macro.Slug})
			if s.broker != nil {
				_ = s.broker.PublishConversation(ctx, convID, realtime.Event{
					Type:    "STATUS_CHANGED",
					Payload: map[string]any{"status": string(conversation.StatusResolved)},
				})
			}
			if s.onConversationResolved != nil {
				go func(wsID, cID uuid.UUID) {
					rCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					s.onConversationResolved(rCtx, wsID, cID)
				}(actor.WorkspaceID, convID)
			}
			res.ExecutedSteps = append(res.ExecutedSteps, "resolve_conversation")

		case "return_to_ai":
			if _, err := s.convSvc.UpdateStatus(ctx, actor.WorkspaceID, convID, conversation.StatusAIHandling, nil); err != nil {
				return MacroExecutionResult{}, err
			}
			_, _ = s.convSvc.AppendMessage(ctx, actor.WorkspaceID, convID, "system", "system", "人工坐席已通过一键宏将本会话交回 AI 助手继续服务。", map[string]any{"macro_slug": macro.Slug})
			if s.broker != nil {
				_ = s.broker.PublishConversation(ctx, convID, realtime.Event{
					Type:    "STATUS_CHANGED",
					Payload: map[string]any{"status": string(conversation.StatusAIHandling)},
				})
			}
			res.ExecutedSteps = append(res.ExecutedSteps, "return_to_ai")
		}
	}

	if s.authSvc != nil {
		_ = s.authSvc.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "macro.executed", "conversation", convID.String(), map[string]any{
			"macro_id":       macro.ID,
			"macro_slug":     macro.Slug,
			"macro_name":     macro.Name,
			"executed_steps": res.ExecutedSteps,
		})
	}
	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, actor.WorkspaceID, realtime.Event{
			Type:           "MACRO_EXECUTED",
			ConversationID: convID.String(),
			Payload: map[string]any{
				"macro_id":       macro.ID,
				"macro_slug":     macro.Slug,
				"macro_name":     macro.Name,
				"executed_steps": res.ExecutedSteps,
				"tags":           res.Tags,
			},
		})
	}
	return res, nil
}

func macroRowToDTO(r sqlc.DeskMacro) DeskMacro {
	var actions []MacroAction
	_ = json.Unmarshal(r.Actions, &actions)
	if actions == nil {
		actions = []MacroAction{}
	}
	return DeskMacro{
		ID:          fromPGUUID(r.ID),
		Slug:        r.Slug,
		Name:        r.Name,
		Description: r.Description,
		Actions:     actions,
		UpdatedAt:   r.UpdatedAt.Time,
	}
}
