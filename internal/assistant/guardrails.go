package assistant

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/datamask"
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

// MaskCustomerPII masks Chinese mobile numbers, ID card numbers, bank cards, emails,
// landlines, GPS coordinates, and non-loopback IPv4 addresses via internal/datamask
// while preserving e-commerce order IDs (e.g. ORD-10086) and carrier tracking numbers.
func MaskCustomerPII(text string) string {
	return datamask.MaskPII(text)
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
	spacedText, skeletonText := adkruntime.NormalizeForSecurityDetection(text)
	strongest := ""
	var matched []string
	var maskWords []string
	var obfuscatedMaskWords []string

	for i, rule := range rules {
		w := strings.TrimSpace(rule.Word)
		if w == "" {
			continue
		}
		act := strings.ToLower(strings.TrimSpace(rule.Action))
		if act == "" {
			act = SensitiveActionBlock
		}
		id := "workspace_rule_" + strconv.Itoa(i+1)
		switch act {
		case SensitiveActionBlock, SensitiveActionMask, SensitiveActionReview:
		default:
			// Fail closed when rule disposition is malformed.
			return safeOutboundBlockedZH, SensitiveActionBlock, []string{id}, true
		}

		lw := strings.ToLower(w)
		literalHit := false
		if isShortASCIIWord(lw) {
			literalHit = adkruntime.HasWholeSecurityToken(spacedText, lw)
		} else {
			literalHit = strings.Contains(lowerText, lw)
		}
		obfuscatedHit := false
		if !literalHit {
			obfuscatedHit = matchesNormalizedSensitiveWord(spacedText, skeletonText, w)
		}
		if !literalHit && !obfuscatedHit {
			continue
		}
		matched = append(matched, id)
		switch act {
		case SensitiveActionBlock:
			strongest = SensitiveActionBlock
		case SensitiveActionMask:
			if strongest != SensitiveActionBlock {
				strongest = SensitiveActionMask
			}
			if literalHit {
				maskWords = append(maskWords, w)
			} else {
				obfuscatedMaskWords = append(obfuscatedMaskWords, w)
			}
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
	for _, mw := range obfuscatedMaskWords {
		out = replaceObfuscatedSensitiveWord(out, mw, "***")
	}
	return out, strongest, matched, false
}

func isShortASCIIWord(s string) bool {
	if s == "" || utf8.RuneCountInString(s) >= 6 {
		return false
	}
	for _, r := range s {
		if r > 127 || (!unicode.IsLetter(r) && !unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

func matchesNormalizedSensitiveWord(spacedText, skeletonText, rawWord string) bool {
	_, normSkel := adkruntime.NormalizeForSecurityDetection(rawWord)
	if normSkel == "" {
		return false
	}
	hasCJK := false
	for _, r := range normSkel {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			hasCJK = true
			break
		}
	}
	if hasCJK || utf8.RuneCountInString(normSkel) >= 6 {
		return strings.Contains(skeletonText, normSkel)
	}
	return adkruntime.HasWholeSecurityToken(spacedText, normSkel)
}

func replaceObfuscatedSensitiveWord(src, needle, replacement string) string {
	_, skel := adkruntime.NormalizeForSecurityDetection(needle)
	runes := []rune(skel)
	if len(runes) == 0 {
		return src
	}
	const sepPattern = `[\p{Cf}\p{Mn}\p{Me}\s.\-_·•/*|~—–‐‑．。、]*`
	parts := make([]string, len(runes))
	for i, r := range runes {
		parts[i] = regexp.QuoteMeta(string(r))
	}
	re, err := regexp.Compile("(?i)" + strings.Join(parts, sepPattern))
	if err != nil {
		return src
	}
	return re.ReplaceAllString(src, replacement)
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

func protectedReply(ruleID string, en bool) OutboundGuardResult {
	text := safeOutboundBlockedZH
	if en {
		text = safeOutboundBlockedEN
	}
	return OutboundGuardResult{Text: text, Blocked: true, SensitiveAction: SensitiveActionBlock, SensitiveHits: []string{ruleID}}
}

// ApplyOutboundGuardChain checks for protected content first, then executes Vera's strict outbound safety order:
// 1) Premature completed-refund claim check (+ retraction notice if violated)
// 2) Customer PII masking BEFORE sensitive-word detection/logging so audit snippets never leak raw PII
// 3) Sensitive word filter (fail-closed on block/error).
func ApplyOutboundGuardChain(text string, policy TurnGuardPolicy, verifiedRefundCompleted, en bool) OutboundGuardResult {
	if id := adkruntime.OutputRuleID(text); id != "" {
		return protectedReply(id, en)
	}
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
		filtered, act, hits, _ := FilterSensitiveWords(res.Text, policy.SensitiveWords)
		res.SensitiveAction = act
		res.SensitiveHits = hits
		switch act {
		case SensitiveActionBlock:
			res.Blocked = true
			if en {
				res.Text = safeOutboundBlockedEN
			} else {
				res.Text = safeOutboundBlockedZH
			}
		case SensitiveActionMask:
			res.Text = filtered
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
