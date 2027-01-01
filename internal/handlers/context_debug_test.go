package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/conversation"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type contextDebugFakeDB struct {
	conv sqlc.Conversation
	msgs []sqlc.Message
}

func (d *contextDebugFakeDB) Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (d *contextDebugFakeDB) Query(_ context.Context, query string, args ...interface{}) (pgx.Rows, error) {
	if !strings.Contains(query, "FROM messages") {
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
	if len(args) < 2 {
		return nil, fmt.Errorf("unexpected message query args: %d", len(args))
	}
	convID, ok1 := args[0].(pgtype.UUID)
	wsID, ok2 := args[1].(pgtype.UUID)
	if !ok1 || !ok2 {
		return nil, errors.New("unexpected message query arg types")
	}
	rows := make([][]any, 0, len(d.msgs))
	if wsID.Valid && d.conv.WorkspaceID.Valid && wsID.Bytes == d.conv.WorkspaceID.Bytes {
		for _, m := range d.msgs {
			if convID.Valid && m.ConversationID.Valid && convID.Bytes != m.ConversationID.Bytes {
				continue
			}
			rows = append(rows, messageRowValues(m))
		}
	}
	return &contextDebugFakeRows{rows: rows}, nil
}

func (d *contextDebugFakeDB) QueryRow(_ context.Context, query string, args ...interface{}) pgx.Row {
	if !strings.Contains(query, "FROM conversations") {
		return contextDebugFakeRow{err: fmt.Errorf("unexpected query: %s", query)}
	}
	if len(args) < 2 {
		return contextDebugFakeRow{err: fmt.Errorf("unexpected conversation query args: %d", len(args))}
	}
	id, ok1 := args[0].(pgtype.UUID)
	wsID, ok2 := args[1].(pgtype.UUID)
	if !ok1 || !ok2 {
		return contextDebugFakeRow{err: errors.New("unexpected conversation query arg types")}
	}
	if !id.Valid || !wsID.Valid || !d.conv.ID.Valid || !d.conv.WorkspaceID.Valid ||
		id.Bytes != d.conv.ID.Bytes || wsID.Bytes != d.conv.WorkspaceID.Bytes {
		return contextDebugFakeRow{err: pgx.ErrNoRows}
	}
	return contextDebugFakeRow{values: conversationRowValues(d.conv)}
}

type contextDebugFakeRow struct {
	values []any
	err    error
}

func (r contextDebugFakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return assignContextDebugRow(dest, r.values)
}

type contextDebugFakeRows struct {
	rows [][]any
	next int
}

func (r *contextDebugFakeRows) Close()                                       {}
func (r *contextDebugFakeRows) Err() error                                   { return nil }
func (r *contextDebugFakeRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *contextDebugFakeRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *contextDebugFakeRows) Values() ([]any, error)                       { return nil, nil }
func (r *contextDebugFakeRows) RawValues() [][]byte                          { return nil }
func (r *contextDebugFakeRows) Conn() *pgx.Conn                              { return nil }
func (r *contextDebugFakeRows) TypeMap() *pgtype.Map                         { return nil }

func (r *contextDebugFakeRows) Next() bool {
	if r.next >= len(r.rows) {
		return false
	}
	r.next++
	return true
}

func (r *contextDebugFakeRows) Scan(dest ...any) error {
	if r.next <= 0 || r.next > len(r.rows) {
		return errors.New("no current row")
	}
	return assignContextDebugRow(dest, r.rows[r.next-1])
}

func assignContextDebugRow(dest []any, values []any) error {
	if len(dest) != len(values) {
		return fmt.Errorf("scan destinations = %d, values = %d", len(dest), len(values))
	}
	for i := range dest {
		if dest[i] == nil {
			continue
		}
		switch d := dest[i].(type) {
		case *pgtype.UUID:
			v, ok := values[i].(pgtype.UUID)
			if !ok {
				return fmt.Errorf("column %d: expected pgtype.UUID, got %T", i, values[i])
			}
			*d = v
		case *string:
			v, ok := values[i].(string)
			if !ok {
				return fmt.Errorf("column %d: expected string, got %T", i, values[i])
			}
			*d = v
		case *json.RawMessage:
			v, ok := values[i].(json.RawMessage)
			if !ok {
				return fmt.Errorf("column %d: expected json.RawMessage, got %T", i, values[i])
			}
			*d = v
		case *pgtype.Timestamptz:
			v, ok := values[i].(pgtype.Timestamptz)
			if !ok {
				return fmt.Errorf("column %d: expected pgtype.Timestamptz, got %T", i, values[i])
			}
			*d = v
		case *[]string:
			v, ok := values[i].([]string)
			if !ok {
				return fmt.Errorf("column %d: expected []string, got %T", i, values[i])
			}
			*d = v
		default:
			return fmt.Errorf("column %d: unsupported destination %T", i, dest[i])
		}
	}
	return nil
}

func conversationRowValues(c sqlc.Conversation) []any {
	return []any{
		c.ID, c.WorkspaceID, c.VisitorID, c.Status, c.AssignedOperatorID,
		c.VerifiedState, c.SessionState, c.CreatedAt, c.UpdatedAt,
		c.ChannelKind, c.SkillGroupSlug, c.SnoozedUntil, c.Tags,
		c.ContextClearedAt, c.EmbedChannelID, c.ActiveAdkSessionID,
	}
}

func messageRowValues(m sqlc.Message) []any {
	return []any{
		m.ID, m.ConversationID, m.WorkspaceID, m.Role, m.SenderID,
		m.Content, m.Metadata, m.CreatedAt,
	}
}

func newContextDebugTestHandler(db *contextDebugFakeDB) *ContextDebugHandler {
	queries := sqlc.New(db)
	return NewContextDebugHandler(queries, conversation.NewService(queries))
}

func contextDebugRequest(t *testing.T, h *ContextDebugHandler, workspaceID uuid.UUID, convID string) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	router.Get("/api/v1/desk/conversations/{id}/context-debug", h.GetConversationContext)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/desk/conversations/"+convID+"/context-debug", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: workspaceID,
		SubjectID:   uuid.New(),
	}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestContextDebugHandlerWorkspaceIsolationAndShape(t *testing.T) {
	wsA, wsB := uuid.New(), uuid.New()
	visitorID := uuid.New()
	convID := uuid.New()
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	conv := sqlc.Conversation{
		ID:            pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:   pgtype.UUID{Bytes: wsA, Valid: true},
		VisitorID:     pgtype.UUID{Bytes: visitorID, Valid: true},
		Status:        "ai_handling",
		VerifiedState: json.RawMessage(`{}`),
		SessionState:  json.RawMessage(`{"model_slot":"session_slot","model_name":"session-model"}`),
		CreatedAt:     pgtype.Timestamptz{Time: createdAt, Valid: true},
		UpdatedAt:     pgtype.Timestamptz{Time: createdAt, Valid: true},
		Tags:          []string{},
	}

	longExcerpt := strings.Repeat("政", 500)
	meta := map[string]any{
		"model_slot":            "primary",
		"model_name":            "gpt-test",
		"prompt_sha256":         strings.Repeat("a", 64),
		"recommendation_sha256": strings.Repeat("b", 64),
		"tool_steps": []map[string]any{
			{
				"call_id":     "call-1",
				"name":        "search_knowledge",
				"target":      "refund policy",
				"status":      "done",
				"duration_ms": 42,
				"summary":     "found 2 docs",
				"internal":    true,
			},
			{"tool_name": "get_order", "status": "running"},
		},
		"citations": []map[string]any{
			{
				"title":   "Refund Policy",
				"slug":    "refund-policy",
				"score":   0.87,
				"excerpt": longExcerpt,
			},
		},
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		t.Fatalf("marshal meta: %v", err)
	}

	msgs := []sqlc.Message{
		{
			ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: wsA, Valid: true},
			Role:           "visitor",
			Content:        "你好 hello",
			Metadata:       json.RawMessage(`{}`),
			CreatedAt:      pgtype.Timestamptz{Time: createdAt.Add(time.Minute), Valid: true},
		},
		{
			ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: wsA, Valid: true},
			Role:           "assistant",
			Content:        "This is the assistant reply.",
			Metadata:       metaRaw,
			CreatedAt:      pgtype.Timestamptz{Time: createdAt.Add(2 * time.Minute), Valid: true},
		},
	}

	h := newContextDebugTestHandler(&contextDebugFakeDB{conv: conv, msgs: msgs})

	rec := contextDebugRequest(t, h, wsA, convID.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp contextDebugResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ConversationID != convID.String() {
		t.Errorf("conversation_id = %q, want %q", resp.ConversationID, convID.String())
	}
	if resp.ModelSlot != "primary" || resp.ModelName != "gpt-test" {
		t.Errorf("model = (%q, %q), want (primary, gpt-test)", resp.ModelSlot, resp.ModelName)
	}
	if resp.PromptSHA256 != strings.Repeat("a", 64) || resp.RecommendationSHA256 != strings.Repeat("b", 64) {
		t.Errorf("sha fields not parsed: prompt=%q rec=%q", resp.PromptSHA256, resp.RecommendationSHA256)
	}
	if resp.SystemPrompt != assistant.SupportPromptText("") {
		t.Errorf("system_prompt mismatch")
	}
	if !resp.TokenEstimateApproximate {
		t.Errorf("token_estimate_approximate = false, want true")
	}
	if resp.TokenEstimate.System <= 0 || resp.TokenEstimate.History <= 0 || resp.TokenEstimate.Tool <= 0 || resp.TokenEstimate.Citations <= 0 {
		t.Errorf("token breakdown should be positive: %+v", resp.TokenEstimate)
	}
	wantTotal := resp.TokenEstimate.System + resp.TokenEstimate.History + resp.TokenEstimate.Tool + resp.TokenEstimate.Citations
	if resp.TokenEstimate.Total != wantTotal {
		t.Errorf("total = %d, want sum %d", resp.TokenEstimate.Total, wantTotal)
	}
	if len(resp.RecentMessages) != 2 {
		t.Fatalf("recent_messages len = %d, want 2", len(resp.RecentMessages))
	}
	if resp.RecentMessages[0].Role != "visitor" || resp.RecentMessages[1].Role != "assistant" {
		t.Errorf("recent message roles = %q, %q", resp.RecentMessages[0].Role, resp.RecentMessages[1].Role)
	}
	if resp.RecentMessages[0].CreatedAt == "" || resp.RecentMessages[0].Tokens <= 0 {
		t.Errorf("recent message fields missing: %+v", resp.RecentMessages[0])
	}
	if len(resp.Citations) != 1 {
		t.Fatalf("citations len = %d, want 1", len(resp.Citations))
	}
	cit := resp.Citations[0]
	if cit.Title != "Refund Policy" || cit.Slug != "refund-policy" || cit.Score != 0.87 {
		t.Errorf("citation = %+v", cit)
	}
	if utf8.RuneCountInString(cit.Excerpt) != contextDebugExcerptMaxRunes+1 {
		t.Errorf("citation excerpt runes = %d, want %d", utf8.RuneCountInString(cit.Excerpt), contextDebugExcerptMaxRunes+1)
	}
	if len(resp.ToolSteps) != 2 {
		t.Fatalf("tool_steps len = %d, want 2", len(resp.ToolSteps))
	}
	if resp.ToolSteps[0].Name != "search_knowledge" || resp.ToolSteps[0].Status != "done" ||
		resp.ToolSteps[0].Target != "refund policy" || resp.ToolSteps[0].DurationMs != 42 || !resp.ToolSteps[0].Internal {
		t.Errorf("tool step[0] = %+v", resp.ToolSteps[0])
	}
	if resp.ToolSteps[1].Name != "get_order" || resp.ToolSteps[1].Status != "running" {
		t.Errorf("tool step[1] = %+v", resp.ToolSteps[1])
	}
	if resp.LatestAssistantAt != createdAt.Add(2*time.Minute).Format(time.RFC3339) {
		t.Errorf("latest_assistant_at = %q", resp.LatestAssistantAt)
	}

	// Another workspace must not be able to read the conversation.
	other := contextDebugRequest(t, h, wsB, convID.String())
	if other.Code != http.StatusNotFound {
		t.Fatalf("cross-workspace status = %d, want 404; body=%s", other.Code, other.Body.String())
	}
	if !strings.Contains(other.Body.String(), "conversation_not_found") {
		t.Errorf("cross-workspace body = %s, want conversation_not_found", other.Body.String())
	}
}

func TestContextDebugHandlerEmptyConversation(t *testing.T) {
	wsID := uuid.New()
	convID := uuid.New()
	conv := sqlc.Conversation{
		ID:            pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:   pgtype.UUID{Bytes: wsID, Valid: true},
		SessionState:  json.RawMessage(`{}`),
		VerifiedState: json.RawMessage(`{}`),
		Tags:          []string{},
	}
	h := newContextDebugTestHandler(&contextDebugFakeDB{conv: conv})

	rec := contextDebugRequest(t, h, wsID, convID.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"recent_messages":[]`) {
		t.Errorf("recent_messages should be empty array, body=%s", body)
	}
	if !strings.Contains(body, `"citations":[]`) || !strings.Contains(body, `"tool_steps":[]`) {
		t.Errorf("citations/tool_steps should be empty arrays, body=%s", body)
	}
	var resp contextDebugResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ModelSlot != "" || resp.ModelName != "" || resp.PromptSHA256 != "" || resp.LatestAssistantAt != "" {
		t.Errorf("empty conversation should have empty model metadata: %+v", resp)
	}
	if resp.TokenEstimate.System <= 0 || resp.TokenEstimate.History != 0 ||
		resp.TokenEstimate.Tool != 0 || resp.TokenEstimate.Citations != 0 {
		t.Errorf("unexpected token estimate: %+v", resp.TokenEstimate)
	}
	if resp.TokenEstimate.Total != resp.TokenEstimate.System {
		t.Errorf("total = %d, want system %d", resp.TokenEstimate.Total, resp.TokenEstimate.System)
	}
}

func TestContextDebugHandlerInvalidID(t *testing.T) {
	h := newContextDebugTestHandler(&contextDebugFakeDB{})
	rec := contextDebugRequest(t, h, uuid.New(), "not-a-uuid")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestContextDebugBuildResponseWindowAndFallback(t *testing.T) {
	wsID, convID := uuid.New(), uuid.New()
	conv := sqlc.Conversation{
		ID:           pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:  pgtype.UUID{Bytes: wsID, Valid: true},
		SessionState: json.RawMessage(`{"model_slot":"fallback_slot","model_name":"fallback-model"}`),
	}
	msgs := make([]sqlc.Message, 0, 15)
	for i := 0; i < 15; i++ {
		msgs = append(msgs, sqlc.Message{
			ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
			ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
			WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
			Role:           "visitor",
			Content:        fmt.Sprintf("message %d", i),
			Metadata:       json.RawMessage(`{}`),
			CreatedAt:      pgtype.Timestamptz{Time: time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC), Valid: true},
		})
	}
	resp := buildContextDebugResponse(conv, msgs)
	if len(resp.RecentMessages) != contextDebugRecentMessageLimit {
		t.Fatalf("recent_messages len = %d, want %d", len(resp.RecentMessages), contextDebugRecentMessageLimit)
	}
	if resp.RecentMessages[0].Content != "message 3" || resp.RecentMessages[len(resp.RecentMessages)-1].Content != "message 14" {
		t.Errorf("unexpected window: first=%q last=%q", resp.RecentMessages[0].Content, resp.RecentMessages[len(resp.RecentMessages)-1].Content)
	}
	if resp.ModelSlot != "fallback_slot" || resp.ModelName != "fallback-model" {
		t.Errorf("session_state fallback = (%q, %q)", resp.ModelSlot, resp.ModelName)
	}
	if resp.LatestAssistantAt != "" {
		t.Errorf("latest_assistant_at = %q, want empty", resp.LatestAssistantAt)
	}
}

func TestContextDebugMessageTruncation(t *testing.T) {
	wsID, convID := uuid.New(), uuid.New()
	conv := sqlc.Conversation{
		ID:          pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
	}
	longContent := strings.Repeat("长", contextDebugMessageMaxRunes+50)
	msgs := []sqlc.Message{{
		ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		Role:           "assistant",
		Content:        longContent,
		Metadata:       json.RawMessage(`{}`),
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}}
	resp := buildContextDebugResponse(conv, msgs)
	if len(resp.RecentMessages) != 1 {
		t.Fatalf("recent_messages len = %d, want 1", len(resp.RecentMessages))
	}
	got := resp.RecentMessages[0]
	if !got.Truncated {
		t.Errorf("truncated = false, want true")
	}
	if utf8.RuneCountInString(got.Content) != contextDebugMessageMaxRunes+1 {
		t.Errorf("truncated content runes = %d, want %d", utf8.RuneCountInString(got.Content), contextDebugMessageMaxRunes+1)
	}
	if got.Tokens != estimateTokens(longContent) {
		t.Errorf("tokens = %d, want estimate of full content %d", got.Tokens, estimateTokens(longContent))
	}
}

func TestEstimateTokens(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{name: "empty", in: "", want: 0},
		{name: "ascii short", in: "abc", want: 1},
		{name: "ascii 8", in: "abcdefgh", want: 2},
		{name: "cjk", in: "你好世界", want: 4},
		{name: "mixed", in: "你好hello", want: 4},
		{name: "cjk punctuation", in: "你好，世界", want: 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := estimateTokens(tc.in); got != tc.want {
				t.Errorf("estimateTokens(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
	if estimateTokens(strings.Repeat("中", 20)) <= estimateTokens(strings.Repeat("a", 20)) {
		t.Errorf("CJK text should weigh more than ASCII text of the same rune count")
	}
}

func TestParseContextDebugMeta(t *testing.T) {
	raw := json.RawMessage(`{
		"modelSlot": "fast",
		"modelName": "fallback-model",
		"promptSha256": "prompt-sha",
		"recommendationSha256": "rec-sha",
		"citations": [
			{"title": "Doc", "slug": "doc", "score": "0.5", "excerpt": "excerpt text"},
			"not-an-object",
			{"unused": true}
		],
		"tool_steps": [
			{"tool_name": "lookup_order", "target": "ORD-1", "status": "done", "duration_ms": "12.9", "callId": "c1", "dedup": true},
			"not-an-object",
			{"foo": "bar"}
		]
	}`)
	meta := parseContextDebugMeta(raw)
	if meta.ModelSlot != "fast" || meta.ModelName != "fallback-model" {
		t.Errorf("model = (%q, %q)", meta.ModelSlot, meta.ModelName)
	}
	if meta.PromptSHA256 != "prompt-sha" || meta.RecommendationSHA256 != "rec-sha" {
		t.Errorf("sha = (%q, %q)", meta.PromptSHA256, meta.RecommendationSHA256)
	}
	if len(meta.Citations) != 1 {
		t.Fatalf("citations len = %d, want 1", len(meta.Citations))
	}
	if meta.Citations[0].Title != "Doc" || meta.Citations[0].Score != 0.5 || meta.Citations[0].Excerpt != "excerpt text" {
		t.Errorf("citation = %+v", meta.Citations[0])
	}
	if len(meta.ToolSteps) != 1 {
		t.Fatalf("tool_steps len = %d, want 1", len(meta.ToolSteps))
	}
	step := meta.ToolSteps[0]
	if step.Name != "lookup_order" || step.Target != "ORD-1" || step.Status != "done" ||
		step.CallID != "c1" || step.DurationMs != 12 || !step.Dedup {
		t.Errorf("tool step = %+v", step)
	}

	for _, bad := range []string{"", "not-json", "null", "[]"} {
		empty := parseContextDebugMeta(json.RawMessage(bad))
		if empty.ModelSlot != "" || empty.ModelName != "" || len(empty.Citations) != 0 || len(empty.ToolSteps) != 0 {
			t.Errorf("parseContextDebugMeta(%q) = %+v, want empty", bad, empty)
		}
		if empty.Citations == nil || empty.ToolSteps == nil {
			t.Errorf("parseContextDebugMeta(%q) should return non-nil empty slices", bad)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	truncated, flag := truncateRunes("abc", 5)
	if truncated != "abc" || flag {
		t.Errorf("truncateRunes short = (%q, %v), want (abc, false)", truncated, flag)
	}
	truncated, flag = truncateRunes("你好世界", 2)
	if truncated != "你好…" || !flag {
		t.Errorf("truncateRunes long = (%q, %v), want (你好…, true)", truncated, flag)
	}
}
