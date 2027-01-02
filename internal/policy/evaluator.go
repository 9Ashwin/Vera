package policy

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

var validOps = map[string]bool{
	"eq": true, "neq": true,
	"in": true, "not_in": true,
	"gt": true, "gte": true, "lt": true, "lte": true,
	"and": true, "or": true, "not": true,
	"truthy": true, "falsy": true,
	"contains": true,
}

var validDecisions = map[Decision]bool{
	DecisionAllow:           true,
	DecisionDeny:            true,
	DecisionConfirmVisitor:  true,
	DecisionApproveOperator: true,
}

// Validate performs strict fail-closed static validation of a PolicyPack specification.
func (p PolicyPack) Validate() error {
	if p.APIVersion != APIVersion {
		return fmt.Errorf("policy: unsupported api_version %q (want %q)", p.APIVersion, APIVersion)
	}
	if p.Kind != Kind {
		return fmt.Errorf("policy: unsupported kind %q (want %q)", p.Kind, Kind)
	}
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("policy: pack id is required")
	}
	if len(p.Tools) == 0 {
		return fmt.Errorf("policy: pack %q must declare at least one tool policy", p.ID)
	}
	seenTools := make(map[string]bool, len(p.Tools))
	for _, tp := range p.Tools {
		toolName := strings.TrimSpace(tp.ToolName)
		if toolName == "" {
			return fmt.Errorf("policy: pack %q contains tool policy with empty tool_name", p.ID)
		}
		if seenTools[toolName] {
			return fmt.Errorf("policy: pack %q contains duplicate tool policy %q", p.ID, toolName)
		}
		seenTools[toolName] = true
		if tp.DefaultDecision != "" && !validDecisions[tp.DefaultDecision] {
			return fmt.Errorf("policy: tool %q invalid default_decision %q", toolName, tp.DefaultDecision)
		}
		seenRules := make(map[string]bool)
		if tp.OwnershipRule != nil {
			if err := validateGuardRule(toolName, *tp.OwnershipRule, seenRules); err != nil {
				return err
			}
		}
		for _, gr := range tp.Preconditions {
			if err := validateGuardRule(toolName, gr, seenRules); err != nil {
				return err
			}
		}
		for _, tr := range tp.Tiers {
			if strings.TrimSpace(tr.ID) == "" {
				return fmt.Errorf("policy: tool %q contains tier with empty id", toolName)
			}
			if seenRules[tr.ID] {
				return fmt.Errorf("policy: tool %q duplicate rule id %q", toolName, tr.ID)
			}
			seenRules[tr.ID] = true
			if !validDecisions[tr.Decision] {
				return fmt.Errorf("policy: tool %q tier %q invalid decision %q", toolName, tr.ID, tr.Decision)
			}
			if err := validateExpr(toolName, tr.ID, tr.When); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateGuardRule(toolName string, gr GuardRule, seen map[string]bool) error {
	if strings.TrimSpace(gr.ID) == "" {
		return fmt.Errorf("policy: tool %q contains guard rule with empty id", toolName)
	}
	if seen[gr.ID] {
		return fmt.Errorf("policy: tool %q duplicate rule id %q", toolName, gr.ID)
	}
	seen[gr.ID] = true
	return validateExpr(toolName, gr.ID, gr.When)
}

func validateExpr(toolName, ruleID string, expr Expr) error {
	if !validOps[expr.Op] {
		return fmt.Errorf("policy: tool %q rule %q unsupported operator %q", toolName, ruleID, expr.Op)
	}
	switch expr.Op {
	case "and", "or":
		if len(expr.Children) == 0 {
			return fmt.Errorf("policy: tool %q rule %q operator %q requires children", toolName, ruleID, expr.Op)
		}
		for _, ch := range expr.Children {
			if err := validateExpr(toolName, ruleID, ch); err != nil {
				return err
			}
		}
	case "not":
		if len(expr.Children) != 1 {
			return fmt.Errorf("policy: tool %q rule %q operator not requires exactly 1 child", toolName, ruleID)
		}
		return validateExpr(toolName, ruleID, expr.Children[0])
	default:
		if strings.TrimSpace(expr.Field) == "" {
			return fmt.Errorf("policy: tool %q rule %q operator %q requires field", toolName, ruleID, expr.Op)
		}
	}
	return nil
}

// Evaluate deterministically evaluates toolName inside pack against in.
// Fails closed (DecisionDeny) on unknown tools, invalid expressions, or unmet invariants.
func Evaluate(pack PolicyPack, toolName string, in EvalInput) EvalTrace {
	start := time.Now()
	en := strings.EqualFold(strings.TrimSpace(in.Locale), "en")
	trace := EvalTrace{
		PackID:    pack.ID,
		ToolName:  toolName,
		Decision:  DecisionDeny,
		RuleSteps: []RuleStepTrace{},
	}

	idx := slices.IndexFunc(pack.Tools, func(tp ToolPolicy) bool {
		return tp.ToolName == toolName
	})
	if idx < 0 {
		trace.MatchedRuleID = "tool.not_declared"
		trace.DenyMessage = pickMsg(en,
			fmt.Sprintf("Tool %q is not declared in policy pack %q (fail-closed deny).", toolName, pack.ID),
			fmt.Sprintf("工具 %q 未在策略包 %q 中声明（默认拒绝）。", toolName, pack.ID),
		)
		trace.TotalDurationUs = time.Since(start).Microseconds()
		return trace
	}
	tp := pack.Tools[idx]

	runGuard := func(phase string, gr GuardRule) bool {
		rStart := time.Now()
		ok, observed, evalErr := evalExpr(gr.When, in)
		msg := ""
		if evalErr != nil {
			ok = false
			msg = pickMsg(en, "Policy expression error: "+evalErr.Error(), "策略表达式异常："+evalErr.Error())
		} else if !ok {
			msg = interpolateTemplate(pickMsg(en, gr.ReasonEN, gr.ReasonZH), in)
		}
		trace.RuleSteps = append(trace.RuleSteps, RuleStepTrace{
			Phase:         phase,
			RuleID:        gr.ID,
			Name:          gr.Name,
			Passed:        ok,
			ObservedValue: observed,
			Message:       msg,
			DurationUs:    time.Since(rStart).Microseconds(),
		})
		if !ok {
			trace.Decision = DecisionDeny
			trace.MatchedRuleID = gr.ID
			trace.DenyMessage = msg
			trace.TotalDurationUs = time.Since(start).Microseconds()
			return false
		}
		return true
	}

	// 1. Ownership check
	if tp.OwnershipRule != nil && !runGuard("ownership", *tp.OwnershipRule) {
		return trace
	}

	// 2. Preconditions (deny-overrides)
	for _, gr := range tp.Preconditions {
		if !runGuard("precondition", gr) {
			return trace
		}
	}

	// 3. First-match tier routing
	for _, tr := range tp.Tiers {
		rStart := time.Now()
		matched, observed, evalErr := evalExpr(tr.When, in)
		if evalErr != nil {
			trace.RuleSteps = append(trace.RuleSteps, RuleStepTrace{
				Phase:         "tier",
				RuleID:        tr.ID,
				Name:          tr.Name,
				Passed:        false,
				ObservedValue: observed,
				Message:       evalErr.Error(),
				DurationUs:    time.Since(rStart).Microseconds(),
			})
			trace.Decision = DecisionDeny
			trace.MatchedRuleID = tr.ID
			trace.DenyMessage = pickMsg(en, "Policy tier evaluation error: "+evalErr.Error(), "分级策略评估异常："+evalErr.Error())
			trace.TotalDurationUs = time.Since(start).Microseconds()
			return trace
		}
		summary := ""
		if matched {
			summary = interpolateTemplate(pickMsg(en, tr.SummaryEN, tr.SummaryZH), in)
		}
		trace.RuleSteps = append(trace.RuleSteps, RuleStepTrace{
			Phase:         "tier",
			RuleID:        tr.ID,
			Name:          tr.Name,
			Passed:        matched,
			ObservedValue: observed,
			Message:       summary,
			DurationUs:    time.Since(rStart).Microseconds(),
		})
		if matched {
			trace.Decision = tr.Decision
			trace.ApprovalKind = tr.ApprovalKind
			trace.MatchedRuleID = tr.ID
			trace.Summary = summary
			if tr.Decision == DecisionDeny {
				trace.DenyMessage = summary
			}
			trace.TotalDurationUs = time.Since(start).Microseconds()
			return trace
		}
	}

	// 4. Default decision (fail-closed Deny when unset)
	def := tp.DefaultDecision
	if def == "" {
		def = DecisionDeny
	}
	summary := interpolateTemplate(pickMsg(en, tp.DefaultSummaryEN, tp.DefaultSummaryZH), in)
	trace.Decision = def
	trace.MatchedRuleID = "default"
	trace.Summary = summary
	if def == DecisionConfirmVisitor {
		trace.ApprovalKind = "confirmation"
	} else if def == DecisionApproveOperator {
		trace.ApprovalKind = "approval"
	} else if def == DecisionDeny && summary == "" {
		trace.DenyMessage = pickMsg(en, "Denied by default policy rule.", "命中默认拒绝策略。")
	} else if def == DecisionDeny {
		trace.DenyMessage = summary
	}
	trace.RuleSteps = append(trace.RuleSteps, RuleStepTrace{
		Phase:   "default",
		RuleID:  "default",
		Name:    "Default Decision",
		Passed:  def != DecisionDeny,
		Message: summary,
	})
	trace.TotalDurationUs = time.Since(start).Microseconds()
	return trace
}

func evalExpr(expr Expr, in EvalInput) (bool, string, error) {
	switch expr.Op {
	case "and":
		var parts []string
		for _, ch := range expr.Children {
			ok, obs, err := evalExpr(ch, in)
			if err != nil {
				return false, obs, err
			}
			if !ok {
				return false, obs, nil
			}
			if obs != "" {
				parts = append(parts, obs)
			}
		}
		return true, strings.Join(parts, " & "), nil
	case "or":
		var lastObs string
		for _, ch := range expr.Children {
			ok, obs, err := evalExpr(ch, in)
			if err != nil {
				return false, obs, err
			}
			lastObs = obs
			if ok {
				return true, obs, nil
			}
		}
		return false, lastObs, nil
	case "not":
		if len(expr.Children) != 1 {
			return false, "", fmt.Errorf("not requires 1 child")
		}
		ok, obs, err := evalExpr(expr.Children[0], in)
		if err != nil {
			return false, obs, err
		}
		return !ok, "!" + obs, nil
	}

	left, leftExists := lookupPath(in, expr.Field)
	obs := fmt.Sprintf("%s=%v", expr.Field, left)
	target := expr.Value
	if expr.ValueField != "" {
		tv, ok := lookupPath(in, expr.ValueField)
		if !ok {
			return false, obs, nil
		}
		target = tv
		obs = fmt.Sprintf("%s=%v vs %s=%v", expr.Field, left, expr.ValueField, target)
	}

	switch expr.Op {
	case "truthy":
		return leftExists && isTruthy(left), obs, nil
	case "falsy":
		return !leftExists || !isTruthy(left), obs, nil
	case "eq":
		return leftExists && valuesEqual(left, target), obs, nil
	case "neq":
		return !leftExists || !valuesEqual(left, target), obs, nil
	case "in":
		return leftExists && valueInSlice(left, target), obs, nil
	case "not_in":
		return !leftExists || !valueInSlice(left, target), obs, nil
	case "contains":
		if !leftExists {
			return false, obs, nil
		}
		return strings.Contains(strings.ToLower(fmt.Sprint(left)), strings.ToLower(fmt.Sprint(target))), obs, nil
	case "gt", "gte", "lt", "lte":
		if !leftExists {
			return false, obs, nil
		}
		lf, okL := toFloat64(left)
		rf, okR := toFloat64(target)
		if !okL || !okR {
			return false, obs, nil
		}
		switch expr.Op {
		case "gt":
			return lf > rf, obs, nil
		case "gte":
			return lf >= rf, obs, nil
		case "lt":
			return lf < rf, obs, nil
		case "lte":
			return lf <= rf, obs, nil
		}
	default:
		return false, obs, fmt.Errorf("unknown operator %q", expr.Op)
	}
	return false, obs, nil
}

func lookupPath(in EvalInput, path string) (any, bool) {
	head, rest, hasRest := strings.Cut(strings.TrimSpace(path), ".")
	var root map[string]any
	switch head {
	case "principal":
		root = in.Principal
	case "resource":
		root = in.Resource
	case "args":
		root = in.Args
	case "workspace":
		root = in.Workspace
	case "computed":
		root = in.Computed
	default:
		return nil, false
	}
	if !hasRest || root == nil {
		return nil, false
	}
	var cur any = root
	for seg := range strings.SplitSeq(rest, ".") {
		m, ok := cur.(map[string]any)
		if !ok || m == nil {
			return nil, false
		}
		next, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func isTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return strings.TrimSpace(x) != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	default:
		return true
	}
}

func valuesEqual(a, b any) bool {
	if fa, okA := toFloat64(a); okA {
		if fb, okB := toFloat64(b); okB {
			return math.Abs(fa-fb) < 1e-9
		}
	}
	if ba, okA := a.(bool); okA {
		if bb, okB := b.(bool); okB {
			return ba == bb
		}
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(a)), strings.TrimSpace(fmt.Sprint(b)))
}

func valueInSlice(needle any, haystack any) bool {
	switch hs := haystack.(type) {
	case []string:
		for _, item := range hs {
			if valuesEqual(needle, item) {
				return true
			}
		}
	case []any:
		for _, item := range hs {
			if valuesEqual(needle, item) {
				return true
			}
		}
	}
	return false
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func pickMsg(en bool, enMsg, zhMsg string) string {
	if en {
		if enMsg != "" {
			return enMsg
		}
		return zhMsg
	}
	if zhMsg != "" {
		return zhMsg
	}
	return enMsg
}

func interpolateTemplate(tmpl string, in EvalInput) string {
	if !strings.Contains(tmpl, "{{") {
		return tmpl
	}
	out := tmpl
	for {
		start := strings.Index(out, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(out[start:], "}}")
		if end < 0 {
			break
		}
		key := strings.TrimSpace(out[start+2 : start+end])
		val, ok := lookupPath(in, key)
		rep := ""
		if ok && val != nil {
			if f, isF := toFloat64(val); isF && strings.HasSuffix(key, "_cny") || isF && strings.HasSuffix(key, "_usd") {
				rep = fmt.Sprintf("%.2f", f)
			} else if f, isF := toFloat64(val); isF && f == math.Trunc(f) {
				rep = fmt.Sprintf("%.0f", f)
			} else {
				rep = fmt.Sprint(val)
			}
		}
		out = out[:start] + rep + out[start+end+2:]
	}
	return out
}
