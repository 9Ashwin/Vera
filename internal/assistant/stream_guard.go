package assistant

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultStreamHoldbackRunes = 32
	maxLeadFillerCheckRunes    = 96
	maxUnsplitTokenRunes       = 96
)

// streamingOutboundGuard applies sliding-window holdback to live SSE token deltas so
// customer PII (11-digit phones, 18-digit ID cards, 16-19 digit bank cards, emails),
// mask-action sensitive words, and leading English pre-tool filler are sanitized before
// emission while preserving immediate token-by-token TTFT streaming.
type streamingOutboundGuard struct {
	policy          TurnGuardPolicy
	customerEnglish bool
	holdbackRunes   int
	maskRules       []SensitiveWordRule
	leadChecked     bool
	pending         strings.Builder
}

func newStreamingOutboundGuard(policy TurnGuardPolicy, customerEnglish bool) *streamingOutboundGuard {
	var maskRules []SensitiveWordRule
	maxMaskWordRunes := 0
	for _, r := range policy.SensitiveWords {
		if strings.EqualFold(strings.TrimSpace(r.Action), SensitiveActionMask) && strings.TrimSpace(r.Word) != "" {
			maskRules = append(maskRules, r)
			if n := utf8.RuneCountInString(r.Word); n > maxMaskWordRunes {
				maxMaskWordRunes = n
			}
		}
	}

	holdback := 0
	if policy.PIIMaskingEnabled || len(maskRules) > 0 {
		holdback = max(defaultStreamHoldbackRunes, maxMaskWordRunes+8)
	}

	return &streamingOutboundGuard{
		policy:          policy,
		customerEnglish: customerEnglish,
		holdbackRunes:   holdback,
		maskRules:       maskRules,
		leadChecked:     customerEnglish,
	}
}

// Write ingests an incoming model delta and returns any safe, already-sanitized prefix ready to stream.
func (g *streamingOutboundGuard) Write(delta string) string {
	if g == nil || delta == "" {
		return ""
	}
	g.pending.WriteString(delta)
	buf := g.pending.String()

	if !g.leadChecked {
		firstHan := strings.IndexFunc(buf, func(r rune) bool {
			return unicode.Is(unicode.Han, r)
		})
		if firstHan < 0 && utf8.RuneCountInString(buf) <= maxLeadFillerCheckRunes {
			// Hold ASCII-only lead briefly until CJK content arrives so pre-tool English filler is dropped cleanly.
			return ""
		}
		cleaned := stripLeadingEnglishToolFiller(buf, g.customerEnglish, true)
		g.pending.Reset()
		g.pending.WriteString(cleaned)
		buf = cleaned
		g.leadChecked = true
	}

	if g.holdbackRunes <= 0 {
		g.pending.Reset()
		return buf
	}

	runes := []rune(buf)
	if len(runes) <= g.holdbackRunes {
		return ""
	}

	cut := len(runes) - g.holdbackRunes
	// Walk back past contiguous ASCII token characters (digits, emails, order/tracking codes)
	// so multi-chunk phone numbers, ID cards, or emails are never bisected across SSE emissions.
	for cut > 0 && isStreamingTokenRune(runes[cut-1]) {
		cut--
	}
	// Also ensure a multi-character CJK/Unicode mask word straddling the cut boundary is not split.
	if len(g.maskRules) > 0 && cut > 0 {
		bestCut := cut
		for _, r := range g.maskRules {
			wRunes := []rune(strings.ToLower(strings.TrimSpace(r.Word)))
			if len(wRunes) <= 1 {
				continue
			}
			maxOverlap := min(len(wRunes)-1, cut)
			for overlap := maxOverlap; overlap >= 1; overlap-- {
				tail := strings.ToLower(string(runes[cut-overlap : cut]))
				if tail == string(wRunes[:overlap]) {
					if cut-overlap < bestCut {
						bestCut = cut - overlap
					}
					break
				}
			}
		}
		cut = bestCut
	}
	if cut == 0 {
		if len(runes) < maxUnsplitTokenRunes {
			return ""
		}
		cut = len(runes) - g.holdbackRunes
	}

	safePrefix := string(runes[:cut])
	remainder := string(runes[cut:])
	g.pending.Reset()
	g.pending.WriteString(remainder)
	return g.maskChunk(safePrefix)
}

// Flush emits and masks any remaining buffered tail at the end of a non-blocked turn.
func (g *streamingOutboundGuard) Flush() string {
	if g == nil || g.pending.Len() == 0 {
		return ""
	}
	buf := g.pending.String()
	g.pending.Reset()
	if !g.leadChecked {
		buf = stripLeadingEnglishToolFiller(buf, g.customerEnglish, true)
		g.leadChecked = true
	}
	if buf == "" {
		return ""
	}
	return g.maskChunk(buf)
}

// Reset discards buffered pre-tool lead text when the model invokes a function call.
func (g *streamingOutboundGuard) Reset() {
	if g == nil {
		return
	}
	g.pending.Reset()
}

func (g *streamingOutboundGuard) maskChunk(text string) string {
	out := text
	if g.policy.PIIMaskingEnabled {
		out = MaskCustomerPII(out)
	}
	if len(g.maskRules) > 0 {
		filtered, _, _, _ := FilterSensitiveWords(out, g.maskRules)
		out = filtered
	}
	return out
}

func isStreamingTokenRune(r rune) bool {
	if r <= 0x7F {
		return (r >= '0' && r <= '9') ||
			(r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			r == '@' || r == '.' || r == '-' || r == '_' || r == '+'
	}
	return false
}
