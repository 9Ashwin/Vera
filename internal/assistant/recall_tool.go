package assistant

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const maxRecallMessageRunes = 2000

type recallConversationDetailArgs struct {
	MsgID       string `json:"msg_id" jsonschema:"Message index ID from the archived index (e.g. m_0002), a 1-based number, or 'list' to inspect all indexed messages"`
	RangeAround int    `json:"range_around,omitempty" jsonschema:"Number of adjacent messages before and after msg_id to include (0-2, default 1)"`
}

// RegisterRecallTool registers the read-only, conversation-scoped verbatim recall tool
// backing Vera's three-tier context compaction index.
func RegisterRecallTool(engine *Engine) {
	if engine == nil {
		return
	}
	engine.RegisterTool(MustNewTool(
		"recall_conversation_detail",
		"Recall verbatim earlier messages in the current conversation by archived index ID (e.g. m_0002) or list the full message index ('list'). Strictly scoped to the active workspace and conversation.",
		func(ctx context.Context, in recallConversationDetailArgs) (map[string]any, error) {
			tc, ok := TurnContextFrom(ctx)
			if !ok || tc.WorkspaceID == uuid.Nil || tc.ConversationID == uuid.Nil {
				return nil, errors.New("missing conversation turn context")
			}
			if tc.ConvStore == nil {
				return map[string]any{"found": false, "error": "conversation store unavailable"}, nil
			}
			rawMsgs, err := tc.ConvStore.ListMessages(ctx, tc.WorkspaceID, tc.ConversationID)
			if err != nil {
				return nil, fmt.Errorf("recall conversation messages: %w", err)
			}
			msgs := filterIndexableMessages(rawMsgs)
			target := strings.TrimSpace(strings.ToLower(in.MsgID))
			if target == "" || target == "list" {
				entries := make([]map[string]any, 0, len(msgs))
				for i, m := range msgs {
					item := map[string]any{
						"msg_id":  formatRecallMsgID(i + 1),
						"role":    m.Role,
						"preview": compactPreviewRunes(m.Content, maxArchivedPreviewRunes),
					}
					if m.CreatedAt.Valid && !m.CreatedAt.Time.IsZero() {
						item["created_at"] = m.CreatedAt.Time.UTC().Format("2006-01-02 15:04")
					}
					if ents := extractCompactionEntities(m.Content); len(ents) > 0 {
						item["entities"] = ents
					}
					entries = append(entries, item)
				}
				return map[string]any{
					"found":   true,
					"count":   len(entries),
					"entries": entries,
				}, nil
			}

			oneBased, parseErr := parseRecallMsgIndex(target)
			if parseErr != nil || oneBased < 1 || oneBased > len(msgs) {
				return map[string]any{
					"found": false,
					"error": fmt.Sprintf("msg_id %q not found (valid range: m_0001..%s)", in.MsgID, formatRecallMsgID(max(len(msgs), 1))),
				}, nil
			}

			win := in.RangeAround
			if win < 0 {
				win = 0
			}
			if win > 2 {
				win = 2
			}
			lo := max(oneBased-1-win, 0)
			hi := min(oneBased-1+win, len(msgs)-1)
			items := make([]map[string]any, 0, hi-lo+1)
			for i := lo; i <= hi; i++ {
				m := msgs[i]
				content := m.Content
				truncated := false
				runes := []rune(content)
				if len(runes) > maxRecallMessageRunes {
					content = string(runes[:maxRecallMessageRunes]) + "…"
					truncated = true
				}
				item := map[string]any{
					"msg_id":    formatRecallMsgID(i + 1),
					"role":      m.Role,
					"content":   content,
					"truncated": truncated,
				}
				if m.CreatedAt.Valid && !m.CreatedAt.Time.IsZero() {
					item["created_at"] = m.CreatedAt.Time.UTC().Format("2006-01-02T15:04:05Z")
				}
				items = append(items, item)
			}
			return map[string]any{
				"found":    true,
				"msg_id":   formatRecallMsgID(oneBased),
				"count":    len(items),
				"messages": items,
			}, nil
		},
	))
}

func parseRecallMsgIndex(raw string) (int, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if trimmed, ok := strings.CutPrefix(s, "m_"); ok {
		s = trimmed
	} else if trimmed, ok := strings.CutPrefix(s, "m"); ok {
		s = trimmed
	}
	return strconv.Atoi(strings.TrimSpace(s))
}
