package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func contextDebugRequestWithQuery(
	t *testing.T,
	h *ContextDebugHandler,
	workspaceID uuid.UUID,
	convID string,
	query string,
) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	router.Get("/api/v1/desk/conversations/{id}/context-debug", h.GetConversationContext)

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/desk/conversations/"+convID+"/context-debug"+query,
		nil,
	)
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{
		Kind:        auth.PrincipalOperator,
		WorkspaceID: workspaceID,
		SubjectID:   uuid.New(),
	}))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func newContextDebugBudgetFixture() (*contextDebugFakeDB, sqlc.Conversation, uuid.UUID, uuid.UUID) {
	wsID, convID, visitorID := uuid.New(), uuid.New(), uuid.New()
	conv := sqlc.Conversation{
		ID:                 pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:        pgtype.UUID{Bytes: wsID, Valid: true},
		VisitorID:          pgtype.UUID{Bytes: visitorID, Valid: true},
		Status:             "ai_handling",
		VerifiedState:      json.RawMessage(`{}`),
		SessionState:       json.RawMessage(`{}`),
		Tags:               []string{},
		ActiveAdkSessionID: "adk-session-1",
	}
	msgs := []sqlc.Message{{
		ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		Role:           "visitor",
		Content:        "hello",
		Metadata:       json.RawMessage(`{}`),
		CreatedAt:      pgtype.Timestamptz{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true},
	}}
	return &contextDebugFakeDB{conv: conv, msgs: msgs}, conv, wsID, convID
}

func TestContextDebugBudgetQueryParam(t *testing.T) {
	db, _, wsID, convID := newContextDebugBudgetFixture()
	h := newContextDebugTestHandler(db)

	cases := []struct {
		name       string
		query      string
		wantBudget int
		wantSource string
	}{
		{name: "default", query: "", wantBudget: 6000, wantSource: "default"},
		{name: "legal min", query: "?budget_tokens=1000", wantBudget: 1000, wantSource: "query"},
		{name: "legal custom", query: "?budget_tokens=2000", wantBudget: 2000, wantSource: "query"},
		{name: "legal max", query: "?budget_tokens=128000", wantBudget: 128000, wantSource: "query"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := contextDebugRequestWithQuery(t, h, wsID, convID.String(), tc.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			var resp contextDebugResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if resp.Admission.BudgetTokens != tc.wantBudget {
				t.Errorf("budget_tokens = %d, want %d", resp.Admission.BudgetTokens, tc.wantBudget)
			}
			if resp.Admission.BudgetSource != tc.wantSource {
				t.Errorf("budget_source = %q, want %q", resp.Admission.BudgetSource, tc.wantSource)
			}
			if resp.Admission.Policy != "priority_trim" {
				t.Errorf("policy = %q, want priority_trim", resp.Admission.Policy)
			}
			if resp.Admission.TokensBefore != resp.TokenEstimate.Total {
				t.Errorf("tokens_before = %d, want total %d", resp.Admission.TokensBefore, resp.TokenEstimate.Total)
			}
			if resp.Admission.Steps == nil {
				t.Errorf("steps should be non-nil empty array")
			}
		})
	}

	invalid := []string{
		"?budget_tokens=abc",
		"?budget_tokens=999",
		"?budget_tokens=128001",
		"?budget_tokens=1000.5",
		"?budget_tokens=",
	}
	for _, query := range invalid {
		t.Run("invalid "+query, func(t *testing.T) {
			rec := contextDebugRequestWithQuery(t, h, wsID, convID.String(), query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "invalid_budget") {
				t.Errorf("body = %s, want invalid_budget", rec.Body.String())
			}
		})
	}
}

func TestContextDebugCompactionUnavailableWithoutSessionService(t *testing.T) {
	db, _, wsID, convID := newContextDebugBudgetFixture()
	h := newContextDebugTestHandler(db)

	rec := contextDebugRequestWithQuery(t, h, wsID, convID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp contextDebugResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	got := resp.Compaction
	if got.Source != contextDebugCompactionSourceUnavailable {
		t.Errorf("compaction.source = %q, want unavailable", got.Source)
	}
	if got.Enabled {
		t.Errorf("compaction.enabled = true, want false")
	}
	if got.ThresholdTokens != 6000 || got.EventRetentionSize != 10 {
		t.Errorf("compaction config = (%d, %d), want (6000, 10)", got.ThresholdTokens, got.EventRetentionSize)
	}
	if got.SessionID != "" || got.ADKEventCount != 0 || got.CompactionCount != 0 ||
		got.RetainedEvents != 0 || got.LatestCompactedAt != "" || got.LatestSummary != "" {
		t.Errorf("unavailable compaction should be zeroed: %+v", got)
	}
}

func TestContextDebugCompactionUnavailableWhenNoActiveSession(t *testing.T) {
	db, conv, wsID, convID := newContextDebugBudgetFixture()
	conv.ActiveAdkSessionID = ""
	db.conv = conv
	h := newContextDebugTestHandler(db)
	// Non-nil service with no active session id must not touch the DB pool.
	h.SetSessionService(adkruntime.NewPGSessionService(nil))

	rec := contextDebugRequestWithQuery(t, h, wsID, convID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp contextDebugResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Compaction.Source != contextDebugCompactionSourceUnavailable || resp.Compaction.Enabled {
		t.Errorf("compaction = %+v, want unavailable", resp.Compaction)
	}
}

func TestSummarizeADKCompaction(t *testing.T) {
	t1 := time.Date(2026, 2, 1, 1, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 2, 1, 2, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 2, 1, 3, 0, 0, 0, time.UTC)
	t4 := time.Date(2026, 2, 1, 4, 0, 0, 0, time.UTC)
	t5 := time.Date(2026, 2, 1, 5, 0, 0, 0, time.UTC)
	t6 := time.Date(2026, 2, 1, 6, 0, 0, 0, time.UTC)
	t7 := time.Date(2026, 2, 1, 7, 0, 0, 0, time.UTC)

	compact1 := &session.Event{ID: "compact-1", Timestamp: t2}
	compact1.Actions.Compaction = &session.EventCompaction{
		CompactedContent: genai.NewContentFromText("第一份摘要", genai.RoleUser),
	}
	longSummary := strings.Repeat("长", contextDebugCompactionSummaryMaxRunes+50)
	compact2 := &session.Event{ID: "compact-2", Timestamp: t5}
	compact2.Actions.Compaction = &session.EventCompaction{
		CompactedContent: genai.NewContentFromParts([]*genai.Part{
			{Text: longSummary},
			nil,
			{Text: ""},
		}, genai.RoleUser),
	}

	events := []*session.Event{
		{ID: "e0", Timestamp: t1},
		compact1,
		{ID: "e2", Timestamp: t3},
		{ID: "e3", Timestamp: t4},
		compact2,
		{ID: "e5", Timestamp: t6},
		{ID: "e6", Timestamp: t7},
	}
	got := summarizeADKCompaction(events)
	if got.EventCount != 7 {
		t.Errorf("EventCount = %d, want 7", got.EventCount)
	}
	if got.CompactionCount != 2 {
		t.Errorf("CompactionCount = %d, want 2", got.CompactionCount)
	}
	if got.RetainedEvents != 2 {
		t.Errorf("RetainedEvents = %d, want 2", got.RetainedEvents)
	}
	if got.LatestCompactedAt != t5.Format(time.RFC3339) {
		t.Errorf("LatestCompactedAt = %q, want %q", got.LatestCompactedAt, t5.Format(time.RFC3339))
	}
	if utf8.RuneCountInString(got.LatestSummary) != contextDebugCompactionSummaryMaxRunes+1 {
		t.Errorf("summary runes = %d, want %d", utf8.RuneCountInString(got.LatestSummary), contextDebugCompactionSummaryMaxRunes+1)
	}
	if !strings.HasPrefix(got.LatestSummary, "长长长") {
		t.Errorf("summary should come from latest compaction, got prefix %q", got.LatestSummary[:min(12, len(got.LatestSummary))])
	}

	noCompaction := summarizeADKCompaction([]*session.Event{
		{ID: "a", Timestamp: t1},
		{ID: "b", Timestamp: t2},
		nil,
	})
	if noCompaction.EventCount != 3 || noCompaction.CompactionCount != 0 || noCompaction.RetainedEvents != 3 {
		t.Errorf("no-compaction summary = %+v", noCompaction)
	}
	if noCompaction.LatestCompactedAt != "" || noCompaction.LatestSummary != "" {
		t.Errorf("no-compaction latest fields should be empty: %+v", noCompaction)
	}

	trailing := summarizeADKCompaction(events[:5])
	if trailing.RetainedEvents != 0 {
		t.Errorf("compaction at end retained = %d, want 0", trailing.RetainedEvents)
	}
}

func computeContextDebugTotals(resp *contextDebugResponse) {
	history := 0
	for _, m := range resp.RecentMessages {
		history += m.Tokens
	}
	resp.TokenEstimate.History = history
	resp.TokenEstimate.Citations = estimateCitationsTokens(resp.Citations)
	resp.TokenEstimate.Tool = estimateToolStepsTokens(resp.ToolSteps)
	resp.TokenEstimate.Total = resp.TokenEstimate.System + history + resp.TokenEstimate.Citations + resp.TokenEstimate.Tool
}

func TestSimulateContextAdmissionWithinBudget(t *testing.T) {
	resp := contextDebugResponse{
		TokenEstimate: contextDebugTokenEstimate{System: 50},
		RecentMessages: []contextDebugMessage{
			{Role: "visitor", Tokens: 20},
			{Role: "assistant", Tokens: 30},
		},
		Citations: []contextDebugCitation{{Title: "Doc", Score: 0.5, Excerpt: "excerpt"}},
		ToolSteps: []contextDebugToolStep{{Name: "lookup", Summary: "ok"}},
	}
	computeContextDebugTotals(&resp)
	before := resp.TokenEstimate.Total

	admission := simulateContextAdmission(&resp, 128000, "query")
	if !admission.Fits {
		t.Errorf("fits = false, want true")
	}
	if admission.TokensBefore != before || admission.TokensAfter != before {
		t.Errorf("tokens = (%d, %d), want (%d, %d)", admission.TokensBefore, admission.TokensAfter, before, before)
	}
	if admission.OverflowTokens != 0 || admission.DroppedTokens != 0 {
		t.Errorf("overflow/dropped = (%d, %d), want zeros", admission.OverflowTokens, admission.DroppedTokens)
	}
	if len(admission.Steps) != 0 {
		t.Errorf("steps = %+v, want empty", admission.Steps)
	}
	if admission.KeptMessages != 2 || admission.DroppedMessages != 0 ||
		admission.KeptCitations != 1 || admission.DroppedCitations != 0 ||
		admission.KeptToolSteps != 1 || admission.DroppedToolSteps != 0 {
		t.Errorf("kept counts = %+v", admission)
	}
	for _, m := range resp.RecentMessages {
		if !m.Admitted {
			t.Errorf("message should be admitted: %+v", m)
		}
	}
	if !resp.Citations[0].Admitted || !resp.ToolSteps[0].Admitted {
		t.Errorf("citation/tool admitted flags should be true")
	}
}

func TestSimulateContextAdmissionDropsOldestMessagesFirst(t *testing.T) {
	resp := contextDebugResponse{
		TokenEstimate: contextDebugTokenEstimate{System: 100},
		RecentMessages: []contextDebugMessage{
			{Role: "visitor", Content: "old user", Tokens: 100},
			{Role: "assistant", Content: "old assistant", Tokens: 100},
			{Role: "visitor", Content: "latest user", Tokens: 100},
			{Role: "assistant", Content: "latest assistant", Tokens: 100},
		},
	}
	computeContextDebugTotals(&resp)
	budget := resp.TokenEstimate.Total - 100

	admission := simulateContextAdmission(&resp, budget, "query")
	if !admission.Fits {
		t.Fatalf("fits = false, want true; admission=%+v", admission)
	}
	if admission.TokensAfter != budget || admission.OverflowTokens != 0 {
		t.Errorf("tokens_after/overflow = (%d, %d), want (%d, 0)", admission.TokensAfter, admission.OverflowTokens, budget)
	}
	if admission.KeptMessages != 3 || admission.DroppedMessages != 1 || admission.DroppedTokens != 100 {
		t.Errorf("message counts = %+v, want kept 3 dropped 1 dropped_tokens 100", admission)
	}
	gotFlags := []bool{}
	for _, m := range resp.RecentMessages {
		gotFlags = append(gotFlags, m.Admitted)
	}
	wantFlags := []bool{false, true, true, true}
	for i := range wantFlags {
		if gotFlags[i] != wantFlags[i] {
			t.Errorf("admitted = %v, want %v", gotFlags, wantFlags)
			break
		}
	}
	if len(admission.Steps) != 1 || admission.Steps[0].Action != "drop_oldest_messages" ||
		admission.Steps[0].Removed != 1 || admission.Steps[0].TokensAfter != budget {
		t.Errorf("steps = %+v", admission.Steps)
	}
}

func TestSimulateContextAdmissionDropsLowestCitationsByScore(t *testing.T) {
	citations := []contextDebugCitation{
		{Title: "mid first", Score: 0.5, Excerpt: strings.Repeat("a", 80)},
		{Title: "lowest zero", Score: 0, Excerpt: strings.Repeat("b", 120)},
		{Title: "mid second", Score: 0.5, Excerpt: strings.Repeat("c", 80)},
	}
	resp := contextDebugResponse{
		TokenEstimate: contextDebugTokenEstimate{System: 100},
		RecentMessages: []contextDebugMessage{
			{Role: "visitor", Tokens: 100},
			{Role: "assistant", Tokens: 100},
			{Role: "visitor", Tokens: 100},
			{Role: "assistant", Tokens: 100},
		},
		Citations: citations,
	}
	computeContextDebugTotals(&resp)
	citAll := resp.TokenEstimate.Citations
	citAfterOne := estimateCitationsTokens([]contextDebugCitation{citations[0], citations[2]})
	citAfterTwo := estimateCitationsTokens([]contextDebugCitation{citations[2]})
	tokensAfterMessages := resp.TokenEstimate.System + 200 + citAll
	reductionOne := citAll - citAfterOne
	reductionTwo := citAll - citAfterTwo
	if reductionTwo < reductionOne+1 {
		t.Fatalf("test fixture reductions not increasing enough: one=%d two=%d", reductionOne, reductionTwo)
	}
	// Force exactly two citation removals: after the first removal still over by 1,
	// after the second removal within budget.
	budget := tokensAfterMessages - reductionOne - 1

	admission := simulateContextAdmission(&resp, budget, "query")
	if !admission.Fits {
		t.Fatalf("fits = false, want true; admission=%+v", admission)
	}
	if admission.DroppedCitations != 2 || admission.KeptCitations != 1 {
		t.Errorf("citation counts = kept %d dropped %d, want 1/2", admission.KeptCitations, admission.DroppedCitations)
	}
	if resp.Citations[0].Admitted || resp.Citations[1].Admitted || !resp.Citations[2].Admitted {
		t.Errorf("citation admitted = [%v,%v,%v], want [false,false,true]",
			resp.Citations[0].Admitted, resp.Citations[1].Admitted, resp.Citations[2].Admitted)
	}
	if len(admission.Steps) != 2 {
		t.Fatalf("steps = %+v, want 2 steps", admission.Steps)
	}
	if admission.Steps[0].Action != "drop_oldest_messages" || admission.Steps[0].Removed != 2 {
		t.Errorf("step[0] = %+v, want drop_oldest_messages removed 2", admission.Steps[0])
	}
	if admission.Steps[1].Action != "drop_lowest_citations" || admission.Steps[1].Removed != 2 {
		t.Errorf("step[1] = %+v, want drop_lowest_citations removed 2", admission.Steps[1])
	}
	if admission.Steps[1].TokensAfter != admission.TokensAfter {
		t.Errorf("step tokens_after = %d, want %d", admission.Steps[1].TokensAfter, admission.TokensAfter)
	}
}

func TestSimulateContextAdmissionDropsOldestToolSteps(t *testing.T) {
	tools := []contextDebugToolStep{
		{Name: "old_tool", Summary: strings.Repeat("o", 160)},
		{Name: "new_tool", Summary: "short"},
	}
	resp := contextDebugResponse{
		TokenEstimate: contextDebugTokenEstimate{System: 100},
		RecentMessages: []contextDebugMessage{
			{Role: "visitor", Tokens: 100},
			{Role: "assistant", Tokens: 100},
		},
		ToolSteps: tools,
	}
	computeContextDebugTotals(&resp)
	afterDropOldest := resp.TokenEstimate.System + resp.TokenEstimate.History + estimateToolStepsTokens(tools[1:])
	budget := afterDropOldest

	admission := simulateContextAdmission(&resp, budget, "query")
	if !admission.Fits {
		t.Fatalf("fits = false, want true; admission=%+v", admission)
	}
	if admission.KeptToolSteps != 1 || admission.DroppedToolSteps != 1 {
		t.Errorf("tool counts = kept %d dropped %d, want 1/1", admission.KeptToolSteps, admission.DroppedToolSteps)
	}
	if resp.ToolSteps[0].Admitted || !resp.ToolSteps[1].Admitted {
		t.Errorf("tool admitted = [%v,%v], want [false,true]", resp.ToolSteps[0].Admitted, resp.ToolSteps[1].Admitted)
	}
	if len(admission.Steps) != 1 || admission.Steps[0].Action != "drop_oldest_tool_steps" ||
		admission.Steps[0].Removed != 1 || admission.TokensAfter != budget {
		t.Errorf("steps = %+v", admission.Steps)
	}
}

func TestSimulateContextAdmissionOverflow(t *testing.T) {
	resp := contextDebugResponse{
		TokenEstimate: contextDebugTokenEstimate{System: 5000},
		RecentMessages: []contextDebugMessage{
			{Role: "visitor", Content: "old user", Tokens: 100},
			{Role: "visitor", Content: "latest user", Tokens: 1000},
			{Role: "assistant", Content: "latest assistant", Tokens: 1000},
		},
		Citations: []contextDebugCitation{{Title: "Doc", Score: 0.4, Excerpt: strings.Repeat("x", 200)}},
		ToolSteps: []contextDebugToolStep{{Name: "lookup", Summary: strings.Repeat("y", 200)}},
	}
	computeContextDebugTotals(&resp)
	budget := 1000

	admission := simulateContextAdmission(&resp, budget, "query")
	if admission.Fits {
		t.Fatalf("fits = true, want false")
	}
	if admission.TokensAfter <= budget {
		t.Fatalf("tokens_after = %d, want > budget %d", admission.TokensAfter, budget)
	}
	if admission.OverflowTokens != admission.TokensAfter-budget {
		t.Errorf("overflow_tokens = %d, want %d", admission.OverflowTokens, admission.TokensAfter-budget)
	}
	if admission.DroppedMessages != 1 || admission.DroppedCitations != 1 || admission.DroppedToolSteps != 1 {
		t.Errorf("expected all droppable groups dropped: %+v", admission)
	}
	gotActions := []string{}
	for _, step := range admission.Steps {
		gotActions = append(gotActions, step.Action)
	}
	wantActions := []string{
		"drop_oldest_messages",
		"drop_lowest_citations",
		"drop_oldest_tool_steps",
		"overflow",
	}
	if strings.Join(gotActions, ",") != strings.Join(wantActions, ",") {
		t.Errorf("actions = %v, want %v", gotActions, wantActions)
	}
	last := admission.Steps[len(admission.Steps)-1]
	if last.Removed != 0 || last.TokensAfter != admission.TokensAfter {
		t.Errorf("overflow step = %+v", last)
	}
	if resp.RecentMessages[0].Admitted != false || resp.RecentMessages[1].Admitted != true ||
		resp.RecentMessages[2].Admitted != true {
		t.Errorf("oldest message should be dropped and latest user+assistant kept")
	}
}

func TestContextDebugBuyerExternalIDFallsBackToVerifiedState(t *testing.T) {
	conv := sqlc.Conversation{
		SessionState:  json.RawMessage(`{}`),
		VerifiedState: json.RawMessage(`{"buyer_external_id":"buyer-alice"}`),
	}
	if got := contextDebugBuyerExternalID(conv); got != "buyer-alice" {
		t.Fatalf("verified state fallback = %q, want buyer-alice", got)
	}
	conv.SessionState = json.RawMessage(`{"buyer_external_id":"buyer-session"}`)
	if got := contextDebugBuyerExternalID(conv); got != "buyer-session" {
		t.Fatalf("session state preference = %q, want buyer-session", got)
	}
}
