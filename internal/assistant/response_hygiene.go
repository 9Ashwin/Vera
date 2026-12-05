package assistant

import (
	"strings"
	"unicode"
)

func shouldBufferOutbound(policy TurnGuardPolicy) bool {
	if policy.PIIMaskingEnabled {
		return true
	}
	for _, r := range policy.SensitiveWords {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if action == "" || action == "block" || action == "mask" {
			return true
		}
	}
	return false
}

var englishPreToolFillerMarkers = []string{
	"i'll check",
	"i'll look",
	"i'll verify",
	"i'll inspect",
	"i'll retrieve",
	"i will check",
	"i will look",
	"i will verify",
	"let me check",
	"let me look",
	"let me verify",
	"let me find",
	"let me inspect",
	"checking your",
	"looking up",
	"one moment",
	"just a moment",
	"please hold",
	"i'm sorry to hear",
	"i am sorry to hear",
}

// stripLeadingEnglishToolFiller removes English pre-tool filler sentences leaked right before
// Chinese post-tool content when an LLM emits streaming tokens prior to tool invocation.
func stripLeadingEnglishToolFiller(reply string, customerEnglish, usedTools bool) string {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" || customerEnglish {
		return reply
	}
	firstHan := strings.IndexFunc(trimmed, func(r rune) bool {
		return unicode.Is(unicode.Han, r)
	})
	if firstHan <= 0 {
		return reply
	}
	asciiLead := trimmed[:firstHan]
	if !containsAnySubstring(strings.ToLower(asciiLead), englishPreToolFillerMarkers) {
		return reply
	}
	// Strip complete leading filler sentences/lines within the pure-ASCII lead block only,
	// preserving any order IDs or Markdown if the lead starts directly with CJK.
	cur := asciiLead
	for range 4 {
		curLower := strings.ToLower(strings.TrimSpace(cur))
		if !containsAnySubstring(curLower, englishPreToolFillerMarkers) {
			break
		}
		sep := strings.IndexAny(cur, ".!?\n")
		if sep < 0 {
			// Entire ASCII block before Chinese is a single filler phrase without punctuation.
			cur = ""
			break
		}
		cur = strings.TrimLeft(cur[sep+1:], " \t\r\n")
	}
	cleaned := strings.TrimSpace(cur + trimmed[firstHan:])
	if cleaned == "" {
		return reply
	}
	_ = usedTools
	return cleaned
}

// shouldAppendTerminalFollowup prevents duplicating handoff or confirmation notices when
// the assistant's generated reply already informed the customer clearly.
func shouldAppendTerminalFollowup(reply, outcomeStatus string) bool {
	if strings.TrimSpace(reply) == "" {
		return true
	}
	lower := strings.ToLower(reply)
	switch outcomeStatus {
	case "handed_off":
		return !containsAnySubstring(lower, []string{
			"转接", "转人工", "人工客服", "人工专员", "客服专员", "专员跟进", "专员处理",
			"human specialist", "human agent", "live agent", "support specialist",
			"transferred", "connected you", "escalat",
		})
	case "awaiting_approval":
		return !containsAnySubstring(lower, []string{
			"买家确认", "点击确认", "卡片上确认", "确认退款", "确认退货",
			"专员审核", "人工审核", "人工审批", "专员审批", "待审核", "提交审核",
			"confirm on the card", "buyer confirmation", "click confirm",
			"operator approval", "specialist review", "specialist approval", "pending review",
		})
	default:
		return true
	}
}

func containsAnySubstring(text string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
