package assistant

import (
	"context"
	"regexp"
	"strings"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/google/uuid"
)

const (
	// SensitiveActionBlock replaces output/input with a safe deflection reply.
	SensitiveActionBlock = "block"
	// SensitiveActionMask masks matched terms with ***.
	SensitiveActionMask = "mask"
	// SensitiveActionReview allows content while emitting an audit event.
	SensitiveActionReview = "review"

	safeOutboundBlockedZH = "抱歉，当前回复触发了合规过滤规则，无法按原内容发送。如需进一步帮助，我可以为您转接人工客服专员处理。"
	safeOutboundBlockedEN = "Sorry, this response triggered a workspace content compliance rule and cannot be sent as drafted. I can connect you with a human specialist if needed."

	safeInboundBlockedZH = "您好，您的消息包含受限制的内容，暂无法继续处理。请调整表述或直接咨询订单查询、物流进度、退换货与发票政策。"
	safeInboundBlockedEN = "Hello, your message contains restricted content and cannot be processed as submitted. Please rephrase or ask about orders, shipping, returns, or invoice policies."

	quotaExceededZH = "当前咨询额度已达今日上限，为保障服务稳定性暂无法继续由智能助手处理；如需紧急协助请稍后再试或联系人工专员。"
	quotaExceededEN = "The daily assistant usage quota has been reached. Please try again later or reach out to a human support specialist."

	maxItersFallbackZH = "\n\n【服务衔接说明】当前问题核查步骤较多，为避免耽误您的时间，已自动为您转接人工客服专员继续处理，请稍候。"
	maxItersFallbackEN = "\n\n[Next Step] This request requires multiple verification steps, so I have automatically escalated your conversation to a human support specialist to follow up promptly."

	prematureRefundNoticeZH = "\n\n【重要更正说明】上述退款目前尚未实际打款或到账，系统仅按售后流程受理/核实中，最终结果请以审批记录与支付渠道状态为准；已为您转接人工客服专员核实跟进。"
	prematureRefundNoticeEN = "\n\n[Important Clarification] Your refund has NOT been completed or settled yet; it still requires verification/approval before payout. I have escalated this conversation to a human specialist to review and follow up."
)

// SensitiveWordRule defines a configurable content-control keyword and disposition.
type SensitiveWordRule struct {
	Word   string `json:"word"`
	Action string `json:"action"` // block | mask | review
}

// TurnGuardPolicy holds workspace-scoped runtime security, quota, and cache policies.
type TurnGuardPolicy struct {
	PIIMaskingEnabled     bool                `json:"pii_masking_enabled"`
	SensitiveWords        []SensitiveWordRule `json:"sensitive_words"`
	DailyTokenQuota       int64               `json:"daily_token_quota"`
	VisitorDailyTurnQuota int                 `json:"visitor_daily_turn_quota"`
	SemanticCacheEnabled  bool                `json:"semantic_cache_enabled"`
	KBGeneration          int                 `json:"kb_generation"`
	RefundCapCNY          float64             `json:"refund_cap_cny"`
}

// GuardPolicyProvider loads TurnGuardPolicy for workspaceID.
type GuardPolicyProvider func(ctx context.Context, workspaceID uuid.UUID) TurnGuardPolicy

// AutoEscalator triggers a safe system-initiated human handoff from runtime guardrails.
type AutoEscalator func(ctx context.Context, input RunInput, reason, detail string) map[string]any

// GuardAuditRecorder writes structured guardrail audit events (only already-masked snippets).
type GuardAuditRecorder func(ctx context.Context, workspaceID uuid.UUID, actorType, actorID, action, targetType, targetID string, metadata map[string]any) error

// QuotaChecker checks whether workspace daily tokens or visitor daily turns exceed policy quotas.
type QuotaChecker func(ctx context.Context, workspaceID, visitorID uuid.UUID, policy TurnGuardPolicy) (exceeded bool, reason string)

// OutboundGuardResult summarizes the outcome of the ordered outbound guard chain.
type OutboundGuardResult struct {
	Text                 string
	PIIMasked            bool
	Blocked              bool
	SensitiveAction      string
	SensitiveHits        []string
	PrematureRefundClaim bool
}

var (
	cnIDCardRe = regexp.MustCompile(`(?i)[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dX]`)
	cnMobileRe = regexp.MustCompile(`1[3-9]\d{9}`)
	bankCardRe = regexp.MustCompile(`(?:\d{4}[ -]){3}\d{4,7}|\d{16,19}`)
	emailPIIRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
)

// MaskCustomerPII masks Chinese mobile numbers, ID card numbers, bank cards, and emails
// while preserving e-commerce order IDs (e.g. ORD-10086) and carrier tracking numbers (e.g. SF13812345678).
func MaskCustomerPII(text string) string {
	if text == "" {
		return text
	}

	// 1. 18-digit Chinese national ID numbers
	out := replaceWithBoundary(text, cnIDCardRe, func(s string) string {
		if len(s) != 18 {
			return s
		}
		return s[:3] + "***********" + s[len(s)-4:]
	})

	// 2. 16-19 digit bank card numbers (excluding hyphenated order/serial codes preceded by letters)
	out = replaceWithBoundary(out, bankCardRe, func(s string) string {
		digits := stripNonDigits(s)
		if len(digits) < 16 || len(digits) > 19 {
			return s
		}
		return digits[:4] + strings.Repeat("*", len(digits)-8) + digits[len(digits)-4:]
	})

	// 3. 11-digit Chinese mobile phones
	out = replaceWithBoundary(out, cnMobileRe, func(s string) string {
		if len(s) != 11 {
			return s
		}
		return s[:3] + "****" + s[7:]
	})

	// 4. Email addresses
	out = emailPIIRe.ReplaceAllStringFunc(out, func(s string) string {
		at := strings.IndexByte(s, '@')
		if at <= 0 {
			return "***"
		}
		local := s[:at]
		domain := s[at:]
		if len(local) <= 1 {
			return "***" + domain
		}
		return local[:1] + "***" + domain
	})

	return out
}

func stripNonDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func replaceWithBoundary(src string, re *regexp.Regexp, mask func(string) string) string {
	matches := re.FindAllStringIndex(src, -1)
	if len(matches) == 0 {
		return src
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if start > last {
			b.WriteString(src[last:start])
		}
		token := src[start:end]
		if hasAlnumAdjacent(src, start, end) {
			b.WriteString(token)
		} else {
			b.WriteString(mask(token))
		}
		last = end
	}
	if last < len(src) {
		b.WriteString(src[last:])
	}
	return b.String()
}

// hasAlnumAdjacent prevents masking digits inside ASCII identifiers like SF13812345678 or ORD-13812345678,
// while still masking PII embedded directly next to CJK prose (e.g. "手机号13812345678").
func hasAlnumAdjacent(s string, start, end int) bool {
	if start > 0 {
		prev := s[start-1]
		if isASCIIAlnum(prev) {
			return true
		}
		if prev == '-' && start >= 2 && isASCIILetter(s[start-2]) {
			return true
		}
	}
	if end < len(s) {
		next := s[end]
		if isASCIIAlnum(next) {
			return true
		}
	}
	return false
}

func isASCIIAlnum(b byte) bool {
	return isASCIILetter(b) || (b >= '0' && b <= '9')
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// FilterSensitiveWords evaluates rules deterministically (block > mask > review) and fails closed on invalid rules.
func FilterSensitiveWords(text string, rules []SensitiveWordRule) (filtered, action string, hits []string, failClosed bool) {
	if len(rules) == 0 || text == "" {
		return text, "", nil, false
	}
	defer func() {
		if r := recover(); r != nil {
			filtered = safeOutboundBlockedZH
			action = SensitiveActionBlock
			failClosed = true
		}
	}()

	lowerText := strings.ToLower(text)
	strongest := ""
	var matched []string
	var maskWords []string

	for _, rule := range rules {
		w := strings.TrimSpace(rule.Word)
		if w == "" {
			continue
		}
		act := strings.ToLower(strings.TrimSpace(rule.Action))
		if act == "" {
			act = SensitiveActionBlock
		}
		switch act {
		case SensitiveActionBlock, SensitiveActionMask, SensitiveActionReview:
		default:
			// Fail closed when rule disposition is malformed.
			return safeOutboundBlockedZH, SensitiveActionBlock, []string{w}, true
		}

		lw := strings.ToLower(w)
		if !strings.Contains(lowerText, lw) {
			continue
		}
		matched = append(matched, w)
		switch act {
		case SensitiveActionBlock:
			strongest = SensitiveActionBlock
		case SensitiveActionMask:
			if strongest != SensitiveActionBlock {
				strongest = SensitiveActionMask
			}
			maskWords = append(maskWords, w)
		case SensitiveActionReview:
			if strongest == "" {
				strongest = SensitiveActionReview
			}
		}
	}

	if len(matched) == 0 {
		return text, "", nil, false
	}
	if strongest == SensitiveActionBlock {
		return "", SensitiveActionBlock, matched, false
	}
	out := text
	for _, mw := range maskWords {
		out = replaceCaseInsensitive(out, mw, "***")
	}
	return out, strongest, matched, false
}

func replaceCaseInsensitive(src, needle, replacement string) string {
	if needle == "" {
		return src
	}
	return regexp.MustCompile("(?i)"+regexp.QuoteMeta(needle)).ReplaceAllString(src, replacement)
}

var (
	refundCompletionPhrases = []string{
		"已退款",
		"已为您退款",
		"退款已完成",
		"已办理退款",
		"已为您打款",
		"已打款",
		"款项已退",
		"已原路退回",
		"退款已到账",
		"已退回原账户",
		"已退回到您的账户",
		"已帮您退回",
		"refund has been completed",
		"refund has been issued",
		"your refund is complete",
		"funds have been returned",
		"already credited back",
		"refund has been processed",
	}

	refundNegationOrPendingCues = []string{
		"未", "尚未", "没有", "还没", "不能", "无法", "审批", "审核", "待确认", "申请中", "等待",
		"not yet", "has not", "haven't", "cannot", "can't", "pending", "awaiting", "requires approval", "will be",
	}
)

// DetectPrematureRefundClaim detects unsupported completed-payout assertions when no verified
// completed refund status was observed from query_order in the current turn.
func DetectPrematureRefundClaim(text string, verifiedRefundCompleted bool) bool {
	if verifiedRefundCompleted || strings.TrimSpace(text) == "" {
		return false
	}
	clauses := splitGuardClauses(text)
	for _, clause := range clauses {
		trimmed := strings.TrimSpace(clause)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		matchedPositive := false
		for _, phrase := range refundCompletionPhrases {
			if strings.Contains(lower, phrase) {
				matchedPositive = true
				break
			}
		}
		if !matchedPositive {
			continue
		}
		negated := false
		for _, neg := range refundNegationOrPendingCues {
			if strings.Contains(lower, neg) {
				negated = true
				break
			}
		}
		if !negated {
			return true
		}
	}
	return false
}

func splitGuardClauses(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '。', '！', '？', '.', '!', '?', '\n', '；', ';', '，', ',':
			return true
		default:
			return false
		}
	})
}

// ApplyOutboundGuardChain executes Vera's strict outbound safety order:
// 1) Premature completed-refund claim check (+ retraction notice if violated)
// 2) Customer PII masking BEFORE sensitive-word detection/logging so audit snippets never leak raw PII
// 3) Sensitive word filter (fail-closed on block/error).
func ApplyOutboundGuardChain(text string, policy TurnGuardPolicy, verifiedRefundCompleted, en bool) OutboundGuardResult {
	res := OutboundGuardResult{Text: text}

	if DetectPrematureRefundClaim(res.Text, verifiedRefundCompleted) {
		res.PrematureRefundClaim = true
		if en {
			res.Text += prematureRefundNoticeEN
		} else {
			res.Text += prematureRefundNoticeZH
		}
	}

	if policy.PIIMaskingEnabled {
		masked := MaskCustomerPII(res.Text)
		if masked != res.Text {
			res.PIIMasked = true
			res.Text = masked
		}
	}

	if len(policy.SensitiveWords) > 0 {
		filtered, act, hits, failClosed := FilterSensitiveWords(res.Text, policy.SensitiveWords)
		res.SensitiveAction = act
		res.SensitiveHits = hits
		switch act {
		case SensitiveActionBlock:
			res.Blocked = true
			if failClosed && en {
				res.Text = safeOutboundBlockedEN
			} else if en {
				res.Text = safeOutboundBlockedEN
			} else {
				res.Text = safeOutboundBlockedZH
			}
		case SensitiveActionMask:
			res.Text = filtered
		default:
			_ = failClosed
		}
	}

	return res
}

func selectSafeInboundBlockedReply(text string) string {
	if adkruntime.IsLikelyEnglish(text) {
		return safeInboundBlockedEN
	}
	return safeInboundBlockedZH
}

func selectQuotaExceededReply(en bool) string {
	if en {
		return quotaExceededEN
	}
	return quotaExceededZH
}

func selectMaxItersFallbackNotice(en bool) string {
	if en {
		return maxItersFallbackEN
	}
	return maxItersFallbackZH
}
