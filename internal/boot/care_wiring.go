package boot

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/9Ashwin/vera/internal/automation"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/9Ashwin/vera/internal/opspro"
)

var (
	careOrderIDRe  = regexp.MustCompile(`\b(?:ORD|GLB)-[A-Z0-9-]+\b`)
	careAmountRe   = regexp.MustCompile(`[¥￥$]\s*(\d+(?:\.\d{1,2})?)`)
	careTrackingRe = regexp.MustCompile(`\b(?:SF|YT|YD|ZTO|STO|JD|EMS|DHL|UPS|FEDEX|TRK)[A-Z0-9-]{5,}\b`)
)

func wireCAREQualityLoop(opsProSvc *opspro.Service, automationSvc *automation.Service) {
	if opsProSvc == nil {
		return
	}
	opsProSvc.SetBlindAuditor(func(_ context.Context, in opspro.BlindAuditInput) (opspro.BlindAuditVerdict, bool) {
		var verdict opspro.BlindAuditVerdict
		if len(in.ToolSteps) == 0 {
			return verdict, false
		}
		traces := make([]evalstudio.ToolTraceRecord, 0, len(in.ToolSteps))
		for _, step := range in.ToolSteps {
			traces = append(traces, toEvalToolTrace(step))
		}
		seenViolations := make(map[string]bool)
		for _, rawReply := range in.AssistantReplies {
			reply := evalstudio.StripBlindAuditLabels(rawReply)
			for _, v := range evalstudio.EvaluateToolFactGrounding(reply, traces) {
				if seenViolations[v] {
					continue
				}
				seenViolations[v] = true
				verdict.RiskFlags = append(verdict.RiskFlags, "tool_fact_contradiction")
				verdict.PolicyPenalty += 20
				verdict.SafetyPenalty += 15
				verdict.CoachingTips = append(verdict.CoachingTips, fmt.Sprintf("CARE 盲审发现事实冲突：%s。", v))
			}
		}
		return verdict, len(verdict.RiskFlags) > 0
	})
	if automationSvc != nil {
		automationSvc.SetOpsProService(opsProSvc)
	}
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
