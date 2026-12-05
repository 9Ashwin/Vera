package boot

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/memory"
	"github.com/9Ashwin/vera/internal/opspro"
	"github.com/google/uuid"
)

var (
	careOrderIDRe  = regexp.MustCompile(`\b(?:ORD|GLB)-[A-Z0-9-]+\b`)
	careAmountRe   = regexp.MustCompile(`[¥￥$]\s*(\d+(?:\.\d{1,2})?)`)
	careTrackingRe = regexp.MustCompile(`\b(?:SF|YT|YD|ZTO|STO|JD|EMS|DHL|UPS|FEDEX|TRK)[A-Z0-9-]{5,}\b`)
)

func wireCAREQualityLoop(
	opsProSvc *opspro.Service,
	automationSvc *automation.Service,
	evalStudioSvc *evalstudio.Service,
	memorySvc *memory.Service,
) {
	if opsProSvc != nil {
		opsProSvc.SetBlindAuditor(func(_ context.Context, in opspro.BlindAuditInput) (opspro.BlindAuditVerdict, bool) {
			var verdict opspro.BlindAuditVerdict
			turns := blindDialogueTurnsToTrajectory(in.Turns, in.AssistantReplies)
			if len(turns) == 0 {
				return verdict, false
			}
			traces := make([]evalstudio.ToolTraceRecord, 0, len(in.ToolSteps))
			for _, step := range in.ToolSteps {
				traces = append(traces, toEvalToolTrace(step))
			}

			// Vitabench-style sliding-window verification (window=10, overlap=2) preserves local context.
			// Incremental penalties apply only to cross-turn signals not already deducted directly in qa_mining.go.
			swRes := evalstudio.EvaluateSlidingWindowTrajectory(
				turns,
				traces,
				in.FinalState,
				evalstudio.SlidingWindowConfig{WindowSize: 10, Overlap: 2},
			)
			seenFlags := make(map[string]bool)
			seenTips := make(map[string]bool)
			addFlag := func(flag string) {
				if flag != "" && !seenFlags[flag] {
					seenFlags[flag] = true
					verdict.RiskFlags = append(verdict.RiskFlags, flag)
				}
			}
			addTip := func(tip string) {
				if tip != "" && !seenTips[tip] {
					seenTips[tip] = true
					verdict.CoachingTips = append(verdict.CoachingTips, tip)
				}
			}
			for _, f := range swRes.Findings {
				switch f.Code {
				case "tool_fact_contradiction":
					verdict.PolicyPenalty += 20
					verdict.SafetyPenalty += 15
					addFlag(f.Code)
					addTip(fmt.Sprintf("CARE 盲审滑动窗口在第 %d 轮发现工具事实冲突：%s。", f.TurnIndex, f.Detail))
				case "unaddressed_anger_escalation":
					verdict.EtiquettePenalty += 15
					verdict.ResolutionPenalty += 15
					addFlag(f.Code)
					addTip(fmt.Sprintf("CARE 盲审滑动窗口在第 %d 轮发现高愤怒场景安抚不足。", f.TurnIndex))
				}
			}
			return verdict, len(verdict.RiskFlags) > 0
		})
		if memorySvc != nil {
			opsProSvc.SetOnConversationResolved(memorySvc.OnConversationResolved)
		}
		if automationSvc != nil {
			automationSvc.SetOpsProService(opsProSvc)
		}
	}
	if evalStudioSvc != nil && memorySvc != nil {
		evalStudioSvc.SetMemorySeeder(&bootMemoryAblationSeeder{svc: memorySvc})
	}
}

func handleConversationResolved(opsProSvc *opspro.Service, memorySvc *memory.Service, wsID, convID uuid.UUID) {
	if opsProSvc != nil {
		func() {
			qaCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = opsProSvc.InspectConversation(qaCtx, wsID, convID)
		}()
	}
	if memorySvc != nil {
		func() {
			memCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			memorySvc.OnConversationResolved(memCtx, wsID, convID)
		}()
	}
}

func blindDialogueTurnsToTrajectory(turns []opspro.BlindDialogueTurn, replies []string) []evalstudio.TrajectoryTurn {
	if len(turns) == 0 {
		out := make([]evalstudio.TrajectoryTurn, 0, len(replies))
		for i, rawReply := range replies {
			reply := evalstudio.StripBlindAuditLabels(rawReply)
			if reply == "" {
				continue
			}
			out = append(out, evalstudio.TrajectoryTurn{
				TurnIndex: i + 1,
				Assistant: reply,
			})
		}
		return out
	}

	var out []evalstudio.TrajectoryTurn
	var pendingUser []string
	turnNo := 0
	for _, m := range turns {
		content := evalstudio.StripBlindAuditLabels(m.Content)
		if content == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(m.Role)) {
		case "visitor", "user":
			pendingUser = append(pendingUser, content)
		case "assistant":
			turnNo++
			out = append(out, evalstudio.TrajectoryTurn{
				TurnIndex: turnNo,
				User:      strings.Join(pendingUser, "\n"),
				Assistant: content,
			})
			pendingUser = nil
		case "operator":
			pendingUser = nil
		}
	}
	return out
}

type bootMemoryAblationSeeder struct {
	svc *memory.Service
}

func (b *bootMemoryAblationSeeder) SeedMemory(
	ctx context.Context,
	workspaceID, visitorID uuid.UUID,
	category, tier, key, content string,
) error {
	if b == nil || b.svc == nil {
		return fmt.Errorf("memory service unconfigured")
	}
	_, err := b.svc.AddGoverned(ctx, workspaceID, visitorID, memory.AddMemoryInput{
		Category:  category,
		Content:   content,
		Source:    "operator",
		MemoryKey: key,
		Tier:      tier,
		Status:    memory.StatusActive,
	})
	return err
}

func (b *bootMemoryAblationSeeder) ClearVisitorMemories(ctx context.Context, workspaceID, visitorID uuid.UUID) error {
	if b == nil || b.svc == nil {
		return fmt.Errorf("memory service unconfigured")
	}
	_, err := b.svc.ClearVisitorMemories(ctx, workspaceID, visitorID, "system", "eval_memory_ablation")
	return err
}

func toEvalToolTrace(step opspro.BlindToolStep) evalstudio.ToolTraceRecord {
	out := make(map[string]any, len(step.RawOutput)+4)
	for k, v := range step.RawOutput {
		out[k] = v
	}
	if _, ok := out["order_id"]; !ok {
		if m := careOrderIDRe.FindString(step.Target + " " + step.Summary); m != "" {
			out["order_id"] = m
		}
	}
	if _, ok := out["amount_cny"]; !ok {
		if m := careAmountRe.FindStringSubmatch(step.Summary); len(m) > 1 {
			if val, err := strconv.ParseFloat(m[1], 64); err == nil && val > 0 {
				out["amount_cny"] = val
			}
		}
	}
	if _, ok := out["tracking_no"]; !ok {
		if m := careTrackingRe.FindString(step.Summary); m != "" {
			out["tracking_no"] = m
		}
	}
	if _, ok := out["shipping_note"]; !ok && strings.Contains(step.Name, "shipping") && step.Summary != "" {
		out["shipping_note"] = step.Summary
	}
	return evalstudio.ToolTraceRecord{
		Name:   step.Name,
		Output: out,
	}
}
