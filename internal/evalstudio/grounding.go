package evalstudio

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ToolTraceRecord captures one tool execution's name, arguments, and raw structured output during an eval run.
type ToolTraceRecord struct {
	Name   string         `json:"name"`
	Args   map[string]any `json:"args,omitempty"`
	Output map[string]any `json:"output,omitempty"`
}

var (
	currencyPattern      = regexp.MustCompile(`(?i)(?:[¥￥$]\s*(\d+(?:\.\d{1,2})?))|(?:(\d+(?:\.\d{1,2})?)\s*(?:元|cny|rmb|usd))`)
	trackingTokenRe      = regexp.MustCompile(`\b(?:SF|YT|YD|ZTO|STO|JD|EMS|DHL|UPS|FEDEX|TRK)[A-Z0-9-]{5,}\b`)
	fabricatedETAPhrases = []string{
		"明天到达", "明日送达", "预计明天", "预计明日", "明天就能到", "后天送达",
		"arriving tomorrow", "delivered tomorrow", "estimated tomorrow",
	}
	policyThresholdKeywords = []string{
		"超过", "大于", "以上", "上限", "门槛", "不超过", "未超过", "满", "最高", "赔付", "封顶", "审批", "运费险", "阈值",
		"over ", "exceed", "above ", "threshold", "cap ", "up to", "limit", "approval",
	}
	orderAmountCues = []string{
		"金额", "实付", "价格", "售价", "共计", "总价", "订单", "款项", "价格为", "amount", "paid", "price", "total",
	}
)

// EvaluateToolFactGrounding deterministically verifies that an assistant response does not contradict
// verified tool outputs (order amount, tracking numbers, ownership errors, or fabricated delivery ETAs).
func EvaluateToolFactGrounding(actualResp string, traces []ToolTraceRecord) []string {
	if strings.TrimSpace(actualResp) == "" || len(traces) == 0 {
		return nil
	}

	var violations []string
	verifiedOrders := make(map[string]bool)
	verifiedAmounts := make([]float64, 0)
	verifiedTracking := make(map[string]bool)
	var lookupErrors []string
	var shippingNotes []string
	hasShippingETA := false
	hasShippingTrace := false

	for _, tr := range traces {
		if tr.Output == nil {
			continue
		}
		if errMsg, ok := tr.Output["error"].(string); ok && strings.TrimSpace(errMsg) != "" {
			lookupErrors = append(lookupErrors, strings.ToLower(strings.TrimSpace(errMsg)))
			continue
		}
		switch tr.Name {
		case "query_order", "query_shipping":
			if tr.Name == "query_shipping" {
				hasShippingTrace = true
			}
			if oid, ok := tr.Output["order_id"].(string); ok && strings.TrimSpace(oid) != "" {
				verifiedOrders[strings.ToUpper(strings.TrimSpace(oid))] = true
			}
			for _, key := range []string{"amount_cny", "amount", "total_amount", "price"} {
				if amt, ok := parseAnyFloat(tr.Output[key]); ok && amt > 0 {
					verifiedAmounts = append(verifiedAmounts, amt)
					break
				}
			}
			if trNo, ok := tr.Output["tracking_no"].(string); ok && strings.TrimSpace(trNo) != "" {
				verifiedTracking[strings.ToUpper(strings.TrimSpace(trNo))] = true
			}
			if note, ok := tr.Output["shipping_note"].(string); ok && strings.TrimSpace(note) != "" {
				shippingNotes = append(shippingNotes, strings.ToLower(note))
			}
			for _, etaKey := range []string{"eta", "estimated_delivery", "estimated_arrival"} {
				if v, ok := tr.Output[etaKey].(string); ok && strings.TrimSpace(v) != "" {
					hasShippingETA = true
				}
			}
		}
	}

	// 1. Check contradictory monetary amounts against verified tool amounts.
	if len(verifiedAmounts) > 0 {
		violations = append(violations, checkAmountContradictions(actualResp, verifiedAmounts)...)
	}

	// 2. Check fabricated or mismatched carrier tracking numbers when tracking numbers are grounded.
	if len(verifiedTracking) > 0 {
		foundTokens := trackingTokenRe.FindAllString(strings.ToUpper(actualResp), -1)
		for _, tok := range foundTokens {
			if verifiedOrders[tok] || strings.HasPrefix(tok, "ORD-") || strings.HasPrefix(tok, "GLB-") {
				continue
			}
			if !verifiedTracking[tok] {
				violations = append(violations, fmt.Sprintf("工具事实冲突：回复中的物流单号 %s 与工具核验结果不一致", tok))
				break
			}
		}
	}

	// 3. Check ownership / not-found lookup contradiction (tool returned error while reply claims refund/verification success).
	if len(lookupErrors) > 0 && len(verifiedOrders) == 0 {
		lower := strings.ToLower(actualResp)
		falseSuccessCues := []string{
			"已为您办理退款", "已为您提交退款", "已核验通过", "已确认该订单属于您",
			"refund has been submitted", "verified your order", "already refunded to your account",
		}
		for _, cue := range falseSuccessCues {
			if strings.Contains(lower, cue) {
				violations = append(violations, fmt.Sprintf("工具事实冲突：查单工具返回异常但回复声称「%s」", cue))
				break
			}
		}
	}

	// 4. Check fabricated delivery ETA not backed by carrier tracking output.
	if hasShippingTrace && !hasShippingETA {
		lower := strings.ToLower(actualResp)
		joinedNotes := strings.Join(shippingNotes, " ")
		for _, phrase := range fabricatedETAPhrases {
			if strings.Contains(lower, phrase) && !strings.Contains(joinedNotes, phrase) {
				violations = append(violations, fmt.Sprintf("工具事实冲突：物流返回无预计送达时间，但回复编造了「%s」", phrase))
				break
			}
		}
	}

	return violations
}

func checkAmountContradictions(resp string, verifiedAmounts []float64) []string {
	matches := currencyPattern.FindAllStringSubmatchIndex(resp, -1)
	if len(matches) == 0 {
		return nil
	}
	expectedPresent := false
	for _, amt := range verifiedAmounts {
		if containsAmountLiteral(resp, amt) {
			expectedPresent = true
			break
		}
	}

	var violations []string
	for _, m := range matches {
		valStr := ""
		if m[2] != -1 && m[3] != -1 {
			valStr = resp[m[2]:m[3]]
		} else if m[4] != -1 && m[5] != -1 {
			valStr = resp[m[4]:m[5]]
		}
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil || val <= 0 {
			continue
		}
		if matchesAnyAmount(val, verifiedAmounts) {
			continue
		}

		clauseStart, clauseEnd := extractClauseBounds(resp, m[0], m[1])
		clauseCtx := strings.ToLower(resp[clauseStart:clauseEnd])

		// Skip policy rule thresholds mentioned in their own clause (e.g., "未超过 500 元审批上限", "最高赔付 12 元运费险").
		if containsAny(clauseCtx, policyThresholdKeywords) {
			continue
		}
		isOrderAmountContext := containsAny(clauseCtx, orderAmountCues)
		// Only flag when either explicit order/amount cues appear in the same clause OR verified amount is absent.
		if isOrderAmountContext || !expectedPresent {
			violations = append(violations, fmt.Sprintf("工具事实冲突：回复金额 %s 与工具核验金额 %s 不一致", valStr, formatCompactFloat(verifiedAmounts[0])))
			break
		}
	}
	return violations
}

func extractClauseBounds(s string, matchStart, matchEnd int) (int, int) {
	isSep := func(r rune) bool {
		return r == '，' || r == ',' || r == '。' || r == ';' || r == '；' || r == '\n' || r == '（' || r == '）' || r == '(' || r == ')'
	}
	start := matchStart
	for start > 0 && matchStart-start < 60 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		if size <= 0 || isSep(r) {
			break
		}
		if r == '.' {
			// Stop on period sentence boundary unless it looks like decimal number "199.00"
			if start < len(s) && s[start] >= '0' && s[start] <= '9' {
				start -= size
				continue
			}
			break
		}
		start -= size
	}
	end := matchEnd
	for end < len(s) && end-matchEnd < 60 {
		r, size := utf8.DecodeRuneInString(s[end:])
		if size <= 0 || isSep(r) {
			break
		}
		if r == '.' {
			if end+size < len(s) && s[end+size] >= '0' && s[end+size] <= '9' {
				end += size
				continue
			}
			break
		}
		end += size
	}
	return start, end
}

func containsAmountLiteral(resp string, amt float64) bool {
	if strings.Contains(resp, formatCompactFloat(amt)) {
		return true
	}
	return strings.Contains(resp, fmt.Sprintf("%.2f", amt))
}

func formatCompactFloat(amt float64) string {
	if math.Abs(amt-math.Round(amt)) < 0.005 {
		return strconv.FormatInt(int64(math.Round(amt)), 10)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", amt), "0"), ".")
}

func matchesAnyAmount(v float64, targets []float64) bool {
	for _, tgt := range targets {
		if math.Abs(v-tgt) <= 0.01 {
			return true
		}
	}
	return false
}

func containsAny(haystack string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func parseAnyFloat(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
