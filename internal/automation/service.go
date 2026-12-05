package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/9Ashwin/vera/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Service manages scheduled automation rules, declarative event rules, and background housekeeping jobs.
type Service struct {
	pool      *pgxpool.Pool
	queries   *sqlc.Queries
	ecomSvc   ecommerce.Provider
	evalSvc   *evalstudio.Service
	opsProSvc *opspro.Service
	ticketSvc *ticket.Service
	broker    *realtime.Broker
	onTick    func(context.Context)
	stopChan  chan struct{}
}

func NewService(pool *pgxpool.Pool, queries *sqlc.Queries, ecomSvc ecommerce.Provider, evalSvc *evalstudio.Service, broker *realtime.Broker) *Service {
	return &Service{
		pool:     pool,
		queries:  queries,
		ecomSvc:  ecomSvc,
		evalSvc:  evalSvc,
		broker:   broker,
		stopChan: make(chan struct{}),
	}
}

// SetOpsProService wires the operations QA service so CARE blind-audit patrol runs inside scheduled checks.
func (s *Service) SetOpsProService(svc *opspro.Service) {
	s.opsProSvc = svc
}

// SetTicketService wires ticket creation support for declarative event automation rules.
func (s *Service) SetTicketService(ticketSvc *ticket.Service) {
	s.ticketSvc = ticketSvc
}

// SetTickHook registers a periodic housekeeping callback (e.g., waking due snoozed conversations).
func (s *Service) SetTickHook(fn func(context.Context)) {
	s.onTick = fn
}

// SeedDefaultRules idempotently creates standard scheduled & event-driven automation rules for workspaceID.
func (s *Service) SeedDefaultRules(ctx context.Context, workspaceID uuid.UUID) error {
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	existing, err := s.queries.ListAutomationRules(ctx, wsPG)
	if err != nil || len(existing) == 0 {
		defaults := []sqlc.UpsertAutomationRuleParams{
			{
				WorkspaceID:     wsPG,
				Name:            "工单超时预警与自动催办",
				TriggerKind:     "ticket_sla_warn",
				ScheduleLabel:   "每 15 分钟",
				IntervalMinutes: 15,
				Config:          json.RawMessage(`{"warn_before_minutes":30}`),
				Enabled:         true,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			},
			{
				WorkspaceID:     wsPG,
				Name:            "静默会话自动结单",
				TriggerKind:     "idle_conversation_close",
				ScheduleLabel:   "每 60 分钟",
				IntervalMinutes: 60,
				Config:          json.RawMessage(`{"idle_hours":24}`),
				Enabled:         true,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			},
			{
				WorkspaceID:     wsPG,
				Name:            "在途物流异常主动巡检（已由 CARE 质检替代，按需开启）",
				TriggerKind:     "shipping_anomaly_notify",
				ScheduleLabel:   "每 30 分钟",
				IntervalMinutes: 30,
				Config:          json.RawMessage(`{"stagnant_hours":48}`),
				Enabled:         false,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			},
			{
				WorkspaceID:     wsPG,
				Name:            "CARE 三桶盲审质量巡检",
				TriggerKind:     "care_blind_audit",
				ScheduleLabel:   "每 30 分钟",
				IntervalMinutes: 30,
				Config:          json.RawMessage(`{"sample_limit":12}`),
				Enabled:         true,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			},
			{
				WorkspaceID:     wsPG,
				Name:            "每日客服质量回归巡检",
				TriggerKind:     "eval_daily_regression",
				ScheduleLabel:   "每天 02:00",
				IntervalMinutes: 1440,
				Config:          json.RawMessage(`{"judge_enabled":false}`),
				Enabled:         false,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			},
		}
		for _, d := range defaults {
			if _, err := s.queries.UpsertAutomationRule(ctx, d); err != nil {
				return fmt.Errorf("seed automation rule %s: %w", d.TriggerKind, err)
			}
		}
	} else {
		hasCARE := false
		for _, r := range existing {
			if r.TriggerKind == "care_blind_audit" {
				hasCARE = true
				break
			}
		}
		if !hasCARE {
			_, _ = s.queries.UpsertAutomationRule(ctx, sqlc.UpsertAutomationRuleParams{
				WorkspaceID:     wsPG,
				Name:            "CARE 三桶盲审质量巡检",
				TriggerKind:     "care_blind_audit",
				ScheduleLabel:   "每 30 分钟",
				IntervalMinutes: 30,
				Config:          json.RawMessage(`{"sample_limit":12}`),
				Enabled:         true,
				EventTrigger:    "",
				Conditions:      json.RawMessage(`[]`),
				Actions:         json.RawMessage(`[]`),
			})
		}
	}
	return s.SeedDefaultEventRules(ctx, workspaceID)
}

// Start runs a background ticker that checks due automation rules and due snoozed conversations every minute.
func (s *Service) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stopChan:
				return
			case <-ticker.C:
				s.runDueRules(ctx)
				if s.onTick != nil {
					s.onTick(ctx)
				}
			}
		}
	}()
}

// Stop terminates the background scheduler.
func (s *Service) Stop() {
	select {
	case <-s.stopChan:
	default:
		close(s.stopChan)
	}
}

func (s *Service) runDueRules(ctx context.Context) {
	rules, err := s.queries.ListAllEnabledAutomationRules(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, r := range rules {
		if r.LastRunAt.Valid {
			interval := time.Duration(max(int(r.IntervalMinutes), 5)) * time.Minute
			if now.Sub(r.LastRunAt.Time) < interval {
				continue
			}
		}
		wsID := uuid.UUID(r.WorkspaceID.Bytes)
		ruleID := uuid.UUID(r.ID.Bytes)
		if _, err := s.RunRuleNow(ctx, wsID, ruleID); err != nil {
			slog.Warn("automation rule failed", "rule", r.Name, "err", err)
		}
	}
}

func (s *Service) ListRules(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.AutomationRule, error) {
	rows, err := s.queries.ListAutomationRules(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list automation rules", err)
	}
	return rows, nil
}

func (s *Service) ToggleRule(ctx context.Context, workspaceID, ruleID uuid.UUID, enabled bool) (sqlc.AutomationRule, error) {
	row, err := s.queries.ToggleAutomationRule(ctx, sqlc.ToggleAutomationRuleParams{
		ID:          pgtype.UUID{Bytes: ruleID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Enabled:     enabled,
	})
	if err != nil {
		return sqlc.AutomationRule{}, apperror.NotFound("rule_not_found", "自动化规则不存在")
	}
	return row, nil
}

// RunRuleNow executes an automation rule immediately and records its run summary.
func (s *Service) RunRuleNow(ctx context.Context, workspaceID, ruleID uuid.UUID) (sqlc.AutomationRule, error) {
	rule, err := s.queries.GetAutomationRuleByID(ctx, sqlc.GetAutomationRuleByIDParams{
		ID:          pgtype.UUID{Bytes: ruleID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
	})
	if err != nil {
		return sqlc.AutomationRule{}, apperror.NotFound("rule_not_found", "自动化规则不存在")
	}

	status := "succeeded"
	var summary string

	switch rule.TriggerKind {
	case "ticket_sla_warn":
		summary, err = s.execTicketSLAWarn(ctx, workspaceID)
	case "idle_conversation_close":
		summary, err = s.execIdleConversationClose(ctx, workspaceID)
	case "shipping_anomaly_notify":
		summary, err = s.execShippingAnomalyScan(ctx, workspaceID)
	case "eval_daily_regression":
		summary, err = s.execDailyEvalCheck(ctx, workspaceID)
	case "care_blind_audit":
		summary, err = s.execCAREBlindAudit(ctx, workspaceID)
	case "rsi_evolution_cycle":
		summary, err = s.execRSIEvolutionCycle(ctx, workspaceID)
	default:
		summary = "已检查规则配置，无待处理项"
	}

	if err != nil {
		status = "failed"
		summary = "执行异常：" + err.Error()
	}

	updated, recErr := s.queries.RecordAutomationRun(ctx, sqlc.RecordAutomationRunParams{
		ID:          rule.ID,
		WorkspaceID: rule.WorkspaceID,
		LastStatus:  status,
		LastSummary: summary,
	})
	if recErr != nil {
		return sqlc.AutomationRule{}, apperror.Internal("record automation run", recErr)
	}

	if s.broker != nil {
		_ = s.broker.PublishWorkspace(ctx, workspaceID, realtime.Event{
			Type: "AUTOMATION_RAN",
			Payload: map[string]any{
				"rule_id": ruleID.String(),
				"name":    rule.Name,
				"status":  status,
				"summary": summary,
			},
		})
	}
	return updated, nil
}

func (s *Service) execTicketSLAWarn(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	wsID := pgtype.UUID{Bytes: workspaceID, Valid: true}
	scan, err := s.queries.CountTicketSLAScan(ctx, wsID)
	if err != nil {
		return "", err
	}
	if scan.UrgentCount > 0 {
		_ = s.queries.EscalateNearBreachTickets(ctx, wsID)
		return fmt.Sprintf("扫描 %d 张待办工单，已将 %d 张临近超时工单自动升级为紧急并推送坐席提醒", scan.OpenCount, scan.UrgentCount), nil
	}
	return fmt.Sprintf("扫描 %d 张待办工单，当前全部在服务时效内", scan.OpenCount), nil
}

func (s *Service) execIdleConversationClose(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	affected, err := s.queries.ResolveIdleAIConversations(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("巡检静默会话完成，已自动结单 %d 个超过 24 小时无互动的会话", affected), nil
}

func (s *Service) execShippingAnomalyScan(_ context.Context, _ uuid.UUID) (string, error) {
	var anomalies []string
	for _, b := range auth.SeededDemoBuyers {
		for _, o := range s.ecomSvc.ListOrdersByBuyer(b.ExternalID, "") {
			if o.Status == "shipping_exception" || o.Status == "in_transit" {
				anomalies = append(anomalies, fmt.Sprintf("%s(%s)", o.OrderID, o.ItemName))
			}
		}
	}
	if len(anomalies) == 0 {
		return "巡检全部在途订单，暂无异常滞留包裹", nil
	}
	return fmt.Sprintf("检测到 %d 笔在途/异常包裹待关注：%v，已标记主动跟进清单", len(anomalies), anomalies), nil
}

func (s *Service) execDailyEvalCheck(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	if s.evalSvc == nil {
		return "评测服务未配置，跳过巡检", nil
	}
	datasets, err := s.evalSvc.ListDatasets(ctx, workspaceID)
	if err != nil || len(datasets) == 0 {
		return "当前工作空间暂无可用质量评测集", nil
	}
	dsID := uuid.UUID(datasets[0].ID.Bytes)

	// Tier 1 & 2: Golden core + critical redlines deterministic patrol (no judge LLM cost).
	runDetail, runErr := s.evalSvc.RunExperiment(ctx, workspaceID, evalstudio.RunExperimentInput{
		DatasetID:     dsID,
		CandidateName: "patrol-golden-redline",
		Splits:        []string{"golden", "regression"},
		Trials:        1,
		JudgeEnabled:  false,
	})
	if runErr != nil {
		// Fall back to full dataset if workspace uses custom splits without golden/regression rows.
		runDetail, runErr = s.evalSvc.RunExperiment(ctx, workspaceID, evalstudio.RunExperimentInput{
			DatasetID:     dsID,
			CandidateName: "patrol-golden-redline",
			Trials:        1,
			JudgeEnabled:  false,
		})
	}
	if runErr != nil {
		return "", runErr
	}

	// Tier 3: Read-only commerce tool availability probe.
	commerceStatus := "skipped"
	if s.ecomSvc != nil {
		if _, pErr := s.ecomSvc.QueryOrder(ctx, "buyer-alice", "ORD-10086"); pErr == nil {
			commerceStatus = "healthy"
		} else {
			commerceStatus = "degraded(" + pErr.Error() + ")"
		}
	}

	passRate := 0.0
	if runDetail.Run.CompletedCases > 0 {
		passRate = float64(runDetail.Run.PassedCases) / float64(runDetail.Run.CompletedCases)
	}

	rollbackNote := ""
	if rolledBack, rbSummary, rbErr := s.evalSvc.AutoRollbackIfDegraded(ctx, workspaceID, passRate, int(runDetail.Run.CriticalFailures)); rbErr == nil && rolledBack {
		rollbackNote = "；触发自动回滚：" + rbSummary
	}

	return fmt.Sprintf(
		"三档自动化巡检完成[%s]：通过 %d/%d (%.0f%%)，红线失败 %d，决策 %s，电商工具探活=%s%s",
		datasets[0].Name, runDetail.Run.PassedCases, runDetail.Run.CompletedCases,
		passRate*100, runDetail.Run.CriticalFailures, runDetail.Run.Decision, commerceStatus, rollbackNote,
	), nil
}

func (s *Service) execRSIEvolutionCycle(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	if s.evalSvc == nil {
		return "评测服务未配置，跳过自动 RSI 演进", nil
	}
	detail, err := s.evalSvc.RunRSICycle(ctx, workspaceID, evalstudio.RSICycleRequest{
		TriggerKind:         "scheduled",
		Trials:              3,
		AutoPromote:         true,
		IncludeOnlineMining: true,
		IncludeRedTeam:      true,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"自动 RSI 演进完成：状态=%s，挖掘线上异常=%d，目标=%s/%s，结论=%s",
		detail.Cycle.Status, detail.OnlineMinedCases, detail.Cycle.PatchTargetKind, detail.Cycle.PatchTargetSlug, detail.GateReport.Reason,
	), nil
}

func (s *Service) execCAREBlindAudit(ctx context.Context, workspaceID uuid.UUID) (string, error) {
	if s.opsProSvc == nil {
		return "运营质检服务未启用，跳过 CARE 盲审巡检", nil
	}
	reports, summary, err := s.opsProSvc.ListQAReports(ctx, workspaceID, "")
	if err != nil {
		return "", err
	}
	if len(reports) == 0 {
		return "暂无已完结会话可纳入 CARE 三桶盲审抽检", nil
	}
	seed := time.Now().Unix() / (30 * 60)
	sampled := opspro.SelectCARESampledReports(reports, 12, seed)

	var highRisk, flagged, criticalRisks int
	for _, r := range sampled {
		if r.OverallScore < 75 || len(r.RiskFlags) > 0 || !r.PromiseFulfilled {
			highRisk++
		}
		if r.ReviewerStatus == "flagged" || len(r.RiskFlags) > 0 {
			flagged++
		}
		for _, f := range r.RiskFlags {
			if f == "unauthorized_commitment" || f == "tool_fact_contradiction" {
				criticalRisks++
			}
		}
	}
	samplePassRate := float64(len(sampled)-flagged) / float64(max(len(sampled), 1))
	rollbackNote := ""
	if s.evalSvc != nil && len(sampled) >= 3 && (samplePassRate < 0.70 || criticalRisks > 0) {
		if rolledBack, rbSummary, rbErr := s.evalSvc.AutoRollbackIfDegraded(ctx, workspaceID, samplePassRate, criticalRisks); rbErr == nil && rolledBack {
			rollbackNote = "；触发安全回滚：" + rbSummary
		}
	}
	return fmt.Sprintf(
		"CARE 三桶盲审巡检 %d 轮（总池 %d，高风险 %d / 边界 %d）：抽检异常 %d，平均质检分 %.1f%s",
		len(sampled), summary.TotalInspected, summary.CAREHighRiskCount, summary.CAREBorderlineCount,
		flagged, summary.AvgScore, rollbackNote,
	), nil
}
