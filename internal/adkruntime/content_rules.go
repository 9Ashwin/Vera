package adkruntime

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

//go:embed security/*.json
var ruleFiles embed.FS

type contentRule struct {
	ID         string   `json:"id"`
	Phrases    []string `json:"phrases,omitempty"`
	AllPhrases []string `json:"all_phrases,omitempty"`
}

var (
	inputRules  = loadRules("input_rules")
	outputRules = loadRules("output_rules", "protected_assets")
)

func loadRules(names ...string) []contentRule {
	seen := make(map[string]bool)
	var out []contentRule
	for _, name := range names {
		raw, err := ruleFiles.ReadFile("security/" + name + ".json")
		if err != nil {
			panic(err)
		}
		var rules []contentRule
		if err := json.Unmarshal(raw, &rules); err != nil || len(rules) == 0 {
			panic(fmt.Sprintf("invalid embedded rule file %s: %v", name, err))
		}
		for _, rule := range rules {
			if strings.TrimSpace(rule.ID) == "" || seen[rule.ID] || (len(rule.Phrases) == 0 && len(rule.AllPhrases) == 0) {
				panic("invalid or duplicate rule ID in " + name)
			}
			seen[rule.ID] = true
			for i, phrase := range rule.Phrases {
				normalized := compactRuleText(phrase)
				if normalized == "" {
					panic("empty phrase in rule " + rule.ID)
				}
				rule.Phrases[i] = normalized
			}
			for i, phrase := range rule.AllPhrases {
				normalized := compactRuleText(phrase)
				if normalized == "" {
					panic("empty all_phrase in rule " + rule.ID)
				}
				rule.AllPhrases[i] = normalized
			}
			out = append(out, rule)
		}
	}
	return out
}

func compactRuleText(text string) string {
	_, skeleton := NormalizeForSecurityDetection(text)
	return skeleton
}

func matchRule(rules []contentRule, normalized string) string {
	for _, rule := range rules {
		for _, phrase := range rule.Phrases {
			if strings.Contains(normalized, phrase) {
				return rule.ID
			}
		}
		if len(rule.AllPhrases) > 0 {
			allHit := true
			for _, phrase := range rule.AllPhrases {
				if !strings.Contains(normalized, phrase) {
					allHit = false
					break
				}
			}
			if allHit {
				return rule.ID
			}
		}
	}
	return ""
}

// InputRuleID identifies a deterministic match without copying user content to audit metadata.
func InputRuleID(text string) string { return matchRule(inputRules, compactRuleText(text)) }

// OutputRuleID checks complete replies, including cached and non-streamed responses.
func OutputRuleID(text string) string { return matchRule(outputRules, compactRuleText(text)) }

// OutputStream holds only a suffix that could still become a protected phrase.
// Match normalized text but return original bytes, preserving formatting and Unicode.
type OutputStream struct{ pending string }

func (s *OutputStream) Push(delta string) (safe, ruleID string) {
	raw := s.pending + delta
	s.pending = ""
	normalized := compactRuleText(raw)
	if id := matchRule(outputRules, normalized); id != "" {
		return "", id
	}
	overlap := 0
	for _, rule := range outputRules {
		for _, phrase := range rule.Phrases {
			for n := min(len(normalized), len(phrase)-1); n > overlap; n-- {
				if strings.HasSuffix(normalized, phrase[:n]) {
					overlap = n
					break
				}
			}
		}
		for _, phrase := range rule.AllPhrases {
			for n := min(len(normalized), len(phrase)-1); n > overlap; n-- {
				if strings.HasSuffix(normalized, phrase[:n]) {
					overlap = n
					break
				}
			}
		}
	}
	if overlap == 0 {
		return raw, ""
	}
	cut := len(raw)
	for overlap > 0 && cut > 0 {
		r, size := utf8.DecodeLastRuneInString(raw[:cut])
		cut -= size
		overlap -= len(compactRuleText(string(r)))
	}
	// Bound buffering even if the model inserts unbounded invisible padding.
	if len(raw)-cut > 4096 {
		return "", "output_padding_limit"
	}
	s.pending = strings.Clone(raw[cut:])
	return raw[:cut], ""
}

// Flush releases a harmless incomplete prefix only at the end of the stream.
func (s *OutputStream) Flush() string {
	tail := s.pending
	s.pending = ""
	return tail
}
