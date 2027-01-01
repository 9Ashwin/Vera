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

func newContextDebugCompactionFixture() (*contextDebugFakeDB, sqlc.Conversation, uuid.UUID, uuid.UUID) {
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

func TestContextDebugCompactionUnavailableWithoutSessionService(t *testing.T) {
	db, _, wsID, convID := newContextDebugCompactionFixture()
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
	db, conv, wsID, convID := newContextDebugCompactionFixture()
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
