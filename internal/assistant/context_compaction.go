package assistant

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

const (
	defaultCompactionRecentKeep     = 6
	defaultCompactionMsgThreshold   = 8
	defaultCompactionTokenThreshold = 2400
	maxArchivedPreviewRunes         = 96
	maxArchivedIndexEntries         = 40
)

var (
	compactionOrderIDRe = regexp.MustCompile(`(?i)\b(?:ORD|GLB|SF)-[A-Z0-9-]+\b`)
	compactionSKURe     = regexp.MustCompile(`(?i)\bSKU-[A-Z0-9-]+\b`)
	compactionAmountRe  = regexp.MustCompile(`[¥￥]\s*\d+(?:\.\d{1,2})?`)
)

// PendingApprovalFact summarizes an active pending confirmation or operator approval
// that must survive context compaction and long multi-turn conversations.
type PendingApprovalFact struct {
	ApprovalID string
	Kind       string
	ToolName   string
	Summary    string
}

// PendingApprovalsProvider returns active pending confirmations/approvals for a conversation.
type PendingApprovalsProvider func(ctx context.Context, workspaceID, conversationID uuid.UUID) ([]PendingApprovalFact, error)

// ArchivedMessageEntry indexes one historical conversation message with a stable recall ID.
type ArchivedMessageEntry struct {
	MsgID     string   `json:"msg_id"`
	Role      string   `json:"role"`
	CreatedAt string   `json:"created_at,omitempty"`
	Entities  []string `json:"entities,omitempty"`
	Preview   string   `json:"preview"`
	Tokens    int      `json:"tokens"`
}

// ConversationCompactionSnapshot captures Vera's non-destructive three-tier context view:
// Tier 1 (Protected Session State), Tier 2 (Archived Index with recall IDs), and Tier 3 (Recent Verbatim Window).
type ConversationCompactionSnapshot struct {
	Triggered           bool                   `json:"triggered"`
	TotalMessages       int                    `json:"total_messages"`
	TotalTokens         int                    `json:"total_tokens"`
	Archived            []ArchivedMessageEntry `json:"archived"`
	RecentVerbatimCount int                    `json:"recent_verbatim_count"`
}

// EstimateConversationTokens estimates token usage using 0.6 tokens per CJK rune
// and 0.3 tokens per non-CJK rune (rounded up, minimum 1 for non-empty text).
func EstimateConversationTokens(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	var cjk, other int
	for _, r := range text {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			cjk++
		} else {
			other++
		}
	}
	est := int(math.Ceil(float64(cjk)*0.6 + float64(other)*0.3))
	return max(est, 1)
}

func formatRecallMsgID(oneBased int) string {
	return fmt.Sprintf("m_%04d", oneBased)
}

func filterIndexableMessages(msgs []sqlc.Message) []sqlc.Message {
	out := make([]sqlc.Message, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case "visitor", "assistant", "operator":
			if strings.TrimSpace(m.Content) != "" {
				out = append(out, m)
			}
		}
	}
	return out
}

func extractCompactionEntities(text string) []string {
	seen := make(map[string]bool)
	var entities []string
	add := func(val string) {
		v := strings.TrimSpace(val)
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		entities = append(entities, v)
	}
	for _, m := range compactionOrderIDRe.FindAllString(text, 6) {
		add(strings.ToUpper(m))
	}
	for _, m := range compactionSKURe.FindAllString(text, 4) {
		add(strings.ToUpper(m))
	}
	for _, m := range compactionAmountRe.FindAllString(text, 4) {
		add(strings.ReplaceAll(m, " ", ""))
	}
	lower := strings.ToLower(text)
	for _, marker := range []struct {
		cue   string
		label string
	}{
		{"发票", "invoice"},
		{"专票", "vat_invoice"},
		{"invoice", "invoice"},
		{"退款", "refund"},
		{"refund", "refund"},
		{"退货", "return"},
		{"return", "return"},
	} {
		if strings.Contains(lower, marker.cue) {
			add(marker.label)
		}
	}
	if len(entities) > 8 {
		entities = entities[:8]
	}
	return entities
}

func compactPreviewRunes(text string, maxRunes int) string {
	clean := strings.Join(strings.Fields(text), " ")
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	return string(runes[:maxRunes]) + "…"
}

// BuildConversationCompactionSnapshot builds a non-destructive archived message index over PostgreSQL
// messages when the conversation exceeds message-count or token thresholds.
func BuildConversationCompactionSnapshot(
	msgs []sqlc.Message,
	recentKeep, msgThreshold, tokenThreshold int,
) ConversationCompactionSnapshot {
	if recentKeep <= 0 {
		recentKeep = defaultCompactionRecentKeep
	}
	if msgThreshold <= 0 {
		msgThreshold = defaultCompactionMsgThreshold
	}
	if tokenThreshold <= 0 {
		tokenThreshold = defaultCompactionTokenThreshold
	}

	indexable := filterIndexableMessages(msgs)
	totalTokens := 0
	for _, m := range indexable {
		totalTokens += EstimateConversationTokens(m.Content)
	}
	snap := ConversationCompactionSnapshot{
		TotalMessages:       len(indexable),
		TotalTokens:         totalTokens,
		RecentVerbatimCount: len(indexable),
		Archived:            []ArchivedMessageEntry{},
	}
	if (len(indexable) <= msgThreshold && totalTokens <= tokenThreshold) || len(indexable) <= recentKeep {
		return snap
	}

	archiveEnd := len(indexable) - recentKeep
	startIdx := 0
	if archiveEnd > maxArchivedIndexEntries {
		startIdx = archiveEnd - maxArchivedIndexEntries
	}
	archived := make([]ArchivedMessageEntry, 0, archiveEnd-startIdx)
	for i := startIdx; i < archiveEnd; i++ {
		m := indexable[i]
		ts := ""
		if m.CreatedAt.Valid && !m.CreatedAt.Time.IsZero() {
			ts = m.CreatedAt.Time.UTC().Format("2006-01-02 15:04")
		}
		archived = append(archived, ArchivedMessageEntry{
			MsgID:     formatRecallMsgID(i + 1),
			Role:      m.Role,
			CreatedAt: ts,
			Entities:  extractCompactionEntities(m.Content),
			Preview:   compactPreviewRunes(m.Content, maxArchivedPreviewRunes),
			Tokens:    EstimateConversationTokens(m.Content),
		})
	}
	snap.Triggered = true
	snap.Archived = archived
	snap.RecentVerbatimCount = recentKeep
	return snap
}

// FormatInstructionBlock renders the Tier-2 archived message index so the model can recall
// verbatim historical statements on demand via recall_conversation_detail.
func (s ConversationCompactionSnapshot) FormatInstructionBlock() string {
	if !s.Triggered || len(s.Archived) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[Archived Conversation Index — call recall_conversation_detail(msg_id) for verbatim details]\n")
	fmt.Fprintf(&b, "Total indexed messages: %d (~%d tokens). Recent %d messages remain verbatim.\n",
		s.TotalMessages, s.TotalTokens, s.RecentVerbatimCount)
	for _, entry := range s.Archived {
		b.WriteString("- ")
		b.WriteString(entry.MsgID)
		b.WriteString(" [")
		b.WriteString(entry.Role)
		if entry.CreatedAt != "" {
			b.WriteByte(' ')
			b.WriteString(entry.CreatedAt)
		}
		b.WriteString("]: ")
		b.WriteString(entry.Preview)
		if len(entry.Entities) > 0 {
			b.WriteString(" {entities: ")
			b.WriteString(strings.Join(entry.Entities, ", "))
			b.WriteByte('}')
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// FormatProtectedSessionStateBlock renders Tier-1 facts that must never be overwritten or dropped
// by rolling compaction summaries.
func FormatProtectedSessionStateBlock(
	extID string,
	verifiedOrders []string,
	shoppingConstraints string,
	pendingApprovals []PendingApprovalFact,
) string {
	var lines []string
	if id := strings.TrimSpace(extID); id != "" {
		lines = append(lines, "Current verified Visitor external_id: "+id)
	}
	if len(verifiedOrders) > 0 {
		clean := slices.Clone(verifiedOrders)
		lines = append(lines, "Verified order_ids in this session: "+strings.Join(clean, ", "))
	}
	if len(pendingApprovals) > 0 {
		parts := make([]string, 0, len(pendingApprovals))
		for _, p := range pendingApprovals {
			label := strings.TrimSpace(p.ToolName)
			if p.Kind != "" {
				label += " (" + strings.TrimSpace(p.Kind) + ")"
			}
			if s := strings.TrimSpace(p.Summary); s != "" {
				label += ": " + compactPreviewRunes(s, 72)
			}
			if label != "" {
				parts = append(parts, label)
			}
		}
		if len(parts) > 0 {
			lines = append(lines, "Pending confirmations/approvals: "+strings.Join(parts, " | "))
		}
	}
	var sections []string
	if len(lines) > 0 {
		sections = append(sections, "[Protected Session State]\n"+strings.Join(lines, "\n"))
	}
	if sc := strings.TrimSpace(shoppingConstraints); sc != "" {
		sections = append(sections, "[Active Shopping Constraints]\n"+sc)
	}
	return strings.Join(sections, "\n\n")
}
