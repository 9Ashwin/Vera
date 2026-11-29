package automation

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// EventContext carries structured attributes evaluated by declarative Event -> Conditions -> Actions rules.
type EventContext struct {
	WorkspaceID    uuid.UUID
	ConversationID uuid.UUID
	VisitorID      uuid.UUID
	EventType      string // conversation_created | visitor_message | handoff_created
	MessageText    string
	BuyerTier      string
	SkillGroup     string
	WaitSeconds    int
	OffHours       bool
}

// RuleCondition defines one predicate checked against EventContext.
type RuleCondition struct {
	Attribute string   `json:"attribute"` // message_text | buyer_tier | skill_group | wait_seconds | off_hours
	Operator  string   `json:"operator"`  // contains_any | eq | gte | buyer_tier_eq | wait_seconds_gte | off_hours_eq
	Values    []string `json:"values"`
}

// RuleAction defines one side-effect executed when all conditions match.
type RuleAction struct {
	Type  string            `json:"type"` // assign_skill_group | add_tag | create_ticket | notify_desk
	Value string            `json:"value,omitempty"`
	Meta  map[string]string `json:"meta,omitempty"`
}

// CreateEventRuleInput validates and stores a declarative event automation rule.
type CreateEventRuleInput struct {
	Name         string          `json:"name"`
	EventTrigger string          `json:"event_trigger"`
	Conditions   []RuleCondition `json:"conditions"`
	Actions      []RuleAction    `json:"actions"`
	Enabled      *bool           `json:"enabled,omitempty"`
}

// EventEvaluationSummary reports which declarative rules fired for an event.
type EventEvaluationSummary struct {
	MatchedRules    []string `json:"matched_rules"`
	ExecutedActions []string `json:"executed_actions"`
}

var supportedEventTriggers = map[string]bool{
	"conversation_created": true,
	"visitor_message":      true,
	"handoff_created":      true,
}

var supportedRuleActionTypes = map[string]bool{
	"assign_skill_group": true,
	"add_tag":            true,
	"create_ticket":      true,
	"notify_desk":        true,
}

// EvaluateConditions returns true if every condition in conditions matches evt (logical AND).
// Empty conditions slice matches unconditionally for the trigger event.
func EvaluateConditions(conditions []RuleCondition, evt EventContext) bool {
	for _, cond := range conditions {
		if !matchCondition(cond, evt) {
			return false
		}
	}
	return true
}

func matchCondition(cond RuleCondition, evt EventContext) bool {
	attr := strings.ToLower(strings.TrimSpace(cond.Attribute))
	op := strings.ToLower(strings.TrimSpace(cond.Operator))

	// Support shorthand operators where attribute may be omitted (e.g. operator: "buyer_tier_eq").
	switch op {
	case "buyer_tier_eq":
		attr = "buyer_tier"
		op = "eq"
	case "wait_seconds_gte":
		attr = "wait_seconds"
		op = "gte"
	case "off_hours_eq":
		attr = "off_hours"
		op = "eq"
	case "contains_any":
		if attr == "" {
			attr = "message_text"
		}
	}

	switch attr {
	case "message_text":
		text := strings.ToLower(evt.MessageText)
		if op == "contains_any" {
			return slices.ContainsFunc(cond.Values, func(v string) bool {
				needle := strings.ToLower(strings.TrimSpace(v))
				return needle != "" && strings.Contains(text, needle)
			})
		}
		if op == "eq" {
			return slices.ContainsFunc(cond.Values, func(v string) bool {
				return strings.EqualFold(strings.TrimSpace(evt.MessageText), strings.TrimSpace(v))
			})
		}
		return false

	case "buyer_tier":
		if op != "eq" {
			return false
		}
		return slices.ContainsFunc(cond.Values, func(v string) bool {
			return strings.EqualFold(strings.TrimSpace(evt.BuyerTier), strings.TrimSpace(v))
		})

	case "skill_group":
		if op != "eq" {
			return false
		}
		return slices.ContainsFunc(cond.Values, func(v string) bool {
			return strings.EqualFold(strings.TrimSpace(evt.SkillGroup), strings.TrimSpace(v))
		})

	case "wait_seconds":
		if op != "gte" || len(cond.Values) == 0 {
			return false
		}
		threshold, err := strconv.Atoi(strings.TrimSpace(cond.Values[0]))
		if err != nil {
			return false
		}
		return evt.WaitSeconds >= threshold

	case "off_hours":
		if op != "eq" || len(cond.Values) == 0 {
			return false
		}
		want := strings.EqualFold(strings.TrimSpace(cond.Values[0]), "true")
		return evt.OffHours == want

	default:
		return false
	}
}

// CreateEventRule validates and creates a new declarative Event -> Conditions -> Actions rule.
func (s *Service) CreateEventRule(ctx context.Context, workspaceID uuid.UUID, in CreateEventRuleInput) (sqlc.AutomationRule, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return sqlc.AutomationRule{}, apperror.BadRequest("empty_name", "rule name is required")
	}
	trigger := strings.TrimSpace(in.EventTrigger)
	if !supportedEventTriggers[trigger] {
		return sqlc.AutomationRule{}, apperror.BadRequest("invalid_event_trigger", "unsupported event_trigger: "+trigger)
	}
	if len(in.Actions) == 0 {
		return sqlc.AutomationRule{}, apperror.BadRequest("empty_actions", "event rule must define at least one action")
	}
	for i, a := range in.Actions {
		if !supportedRuleActionTypes[strings.TrimSpace(a.Type)] {
			return sqlc.AutomationRule{}, apperror.BadRequest("invalid_action", fmt.Sprintf("unsupported action at index %d: %s", i, a.Type))
		}
	}
	condJSON, _ := json.Marshal(in.Conditions)
	if len(condJSON) == 0 || string(condJSON) == "null" {
		condJSON = []byte("[]")
	}
	actJSON, _ := json.Marshal(in.Actions)
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	row, err := s.queries.UpsertAutomationRule(ctx, sqlc.UpsertAutomationRuleParams{
		WorkspaceID:     pgtype.UUID{Bytes: workspaceID, Valid: true},
		Name:            name,
		TriggerKind:     "event_rule",
		ScheduleLabel:   "事件触发: " + trigger,
		IntervalMinutes: 0,
		Config:          json.RawMessage(`{}`),
		Enabled:         enabled,
		EventTrigger:    trigger,
		Conditions:      condJSON,
		Actions:         actJSON,
	})
	if err != nil {
		return sqlc.AutomationRule{}, apperror.Internal("create event automation rule", err)
	}
	return row, nil
}

// SeedDefaultEventRules idempotently seeds starter declarative Event -> Conditions -> Actions rules for workspaceID.
func (s *Service) SeedDefaultEventRules(ctx context.Context, workspaceID uuid.UUID) error {
	existing, err := s.queries.ListAutomationRules(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err == nil {
		for _, r := range existing {
			if r.TriggerKind == "event_rule" {
				return nil
			}
		}
	}
	defaults := []CreateEventRuleInput{
		{
			Name:         "高风险投诉自动分流至 VIP 专席并告警",
			EventTrigger: "visitor_message",
			Conditions: []RuleCondition{
				{
					Attribute: "message_text",
					Operator:  "contains_any",
					Values:    []string{"投诉", "12315", "消协", "律师", "媒体曝光", "complaint", "legal action"},
				},
			},
			Actions: []RuleAction{
				{Type: "assign_skill_group", Value: "vip"},
				{Type: "add_tag", Value: "urgent-escalation"},
				{Type: "notify_desk", Value: "检测到高风险投诉关键词，已自动分流至 VIP 专席，请坐席优先介入。"},
			},
		},
		{
			Name:         "非营业时间转人工自动建单兜底",
			EventTrigger: "handoff_created",
			Conditions: []RuleCondition{
				{
					Attribute: "off_hours",
					Operator:  "eq",
					Values:    []string{"true"},
				},
			},
			Actions: []RuleAction{
				{Type: "add_tag", Value: "off-hours"},
				{Type: "create_ticket", Value: "非营业时间人工转接跟进单", Meta: map[string]string{"category": "general", "priority": "urgent"}},
				{Type: "notify_desk", Value: "非营业时间收到人工转接请求，已自动创建次日优先跟进工单。"},
			},
		},
	}
	for _, d := range defaults {
		if _, err := s.CreateEventRule(ctx, workspaceID, d); err != nil {
			return err
		}
	}
	return nil
}

// EvaluateEvent runs all enabled declarative event rules matching evt.EventType for evt.WorkspaceID.
func (s *Service) EvaluateEvent(ctx context.Context, evt EventContext) EventEvaluationSummary {
	summary := EventEvaluationSummary{}
	if evt.WorkspaceID == uuid.Nil || !supportedEventTriggers[evt.EventType] {
		return summary
	}

	rules, err := s.queries.ListEnabledEventAutomationRules(ctx, sqlc.ListEnabledEventAutomationRulesParams{
		WorkspaceID:  pgtype.UUID{Bytes: evt.WorkspaceID, Valid: true},
		EventTrigger: evt.EventType,
	})
	if err != nil || len(rules) == 0 {
		return summary
	}

	for _, rule := range rules {
		var conditions []RuleCondition
		_ = json.Unmarshal(rule.Conditions, &conditions)
		if !EvaluateConditions(conditions, evt) {
			continue
		}

		var actions []RuleAction
		_ = json.Unmarshal(rule.Actions, &actions)
		ruleSteps := make([]string, 0, len(actions))

		for _, act := range actions {
			step := s.executeRuleAction(ctx, rule, evt, act)
			if step != "" {
				ruleSteps = append(ruleSteps, step)
				summary.ExecutedActions = append(summary.ExecutedActions, step)
			}
		}

		summary.MatchedRules = append(summary.MatchedRules, rule.Name)
		runSummary := fmt.Sprintf("命中事件 %s（会话 %s），执行动作：%s", evt.EventType, shortID(evt.ConversationID), strings.Join(ruleSteps, ", "))
		_, _ = s.queries.RecordAutomationRun(ctx, sqlc.RecordAutomationRunParams{
			ID:          rule.ID,
			WorkspaceID: rule.WorkspaceID,
			LastStatus:  "succeeded",
			LastSummary: runSummary,
		})
	}
	return summary
}

func (s *Service) executeRuleAction(ctx context.Context, rule sqlc.AutomationRule, evt EventContext, act RuleAction) string {
	wsPG := pgtype.UUID{Bytes: evt.WorkspaceID, Valid: true}
	convPG := pgtype.UUID{Bytes: evt.ConversationID, Valid: true}

	switch strings.TrimSpace(act.Type) {
	case "assign_skill_group":
		slug := strings.TrimSpace(act.Value)
		if slug == "" || evt.ConversationID == uuid.Nil {
			return ""
		}
		if _, err := s.queries.SetConversationSkillGroup(ctx, sqlc.SetConversationSkillGroupParams{
			SkillGroupSlug: slug,
			ID:             convPG,
			WorkspaceID:    wsPG,
		}); err != nil {
			slog.Warn("event rule assign_skill_group failed", "rule", rule.Name, "err", err)
			return ""
		}
		return "assign_skill_group:" + slug

	case "add_tag":
		tag := strings.TrimSpace(act.Value)
		if tag == "" || evt.ConversationID == uuid.Nil {
			return ""
		}
		if _, err := s.queries.AddConversationTag(ctx, sqlc.AddConversationTagParams{
			ID:          convPG,
			WorkspaceID: wsPG,
			Column3:     tag,
		}); err != nil {
			slog.Warn("event rule add_tag failed", "rule", rule.Name, "err", err)
			return ""
		}
		return "add_tag:" + tag

	case "create_ticket":
		if s.ticketSvc == nil {
			return ""
		}
		title := cmp.Or(strings.TrimSpace(act.Value), "自动化规则跟进单："+rule.Name)
		category := "general"
		priority := "normal"
		if act.Meta != nil {
			category = cmp.Or(strings.TrimSpace(act.Meta["category"]), category)
			priority = cmp.Or(strings.TrimSpace(act.Meta["priority"]), priority)
		}
		var convPtr, visPtr *uuid.UUID
		if evt.ConversationID != uuid.Nil {
			id := evt.ConversationID
			convPtr = &id
		}
		if evt.VisitorID != uuid.Nil {
			id := evt.VisitorID
			visPtr = &id
		}
		uniqueKey := fmt.Sprintf("autorule:%s:%s", uuid.UUID(rule.ID.Bytes).String(), evt.ConversationID.String())
		created, err := s.ticketSvc.Create(ctx, ticket.CreateInput{
			WorkspaceID:    evt.WorkspaceID,
			ConversationID: convPtr,
			VisitorID:      visPtr,
			UniqueKey:      uniqueKey,
			Title:          title,
			Description:    cmp.Or(strings.TrimSpace(evt.MessageText), fmt.Sprintf("由自动化规则「%s」在事件 %s 触发自动建单。", rule.Name, evt.EventType)),
			Category:       category,
			Priority:       priority,
		})
		if err != nil {
			// Idempotent unique_key conflict is expected if the same rule fires twice on the same conversation.
			return "create_ticket:deduped"
		}
		return "create_ticket:" + uuid.UUID(created.ID.Bytes).String()

	case "notify_desk":
		if s.broker == nil {
			return ""
		}
		msg := cmp.Or(strings.TrimSpace(act.Value), fmt.Sprintf("自动化规则「%s」已触发", rule.Name))
		_ = s.broker.PublishWorkspace(ctx, evt.WorkspaceID, realtime.Event{
			Type:           "AUTOMATION_ALERT",
			ConversationID: evt.ConversationID.String(),
			Payload: map[string]any{
				"rule_id":         uuid.UUID(rule.ID.Bytes).String(),
				"rule_name":       rule.Name,
				"event_trigger":   evt.EventType,
				"conversation_id": evt.ConversationID.String(),
				"message":         msg,
			},
		})
		return "notify_desk"
	}
	return ""
}

func shortID(id uuid.UUID) string {
	if id == uuid.Nil {
		return "-"
	}
	return id.String()[:8]
}
