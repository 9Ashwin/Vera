package adkruntime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestScopedUserIDTenantIsolation(t *testing.T) {
	t.Parallel()

	wsA := uuid.New()
	wsB := uuid.New()
	visID := uuid.New()

	if gotA, gotB := adkruntime.ScopedUserID(wsA, visID, "buyer-1"), adkruntime.ScopedUserID(wsB, visID, "buyer-1"); gotA == gotB {
		t.Fatalf("expected distinct scoped user IDs across workspaces, got %q", gotA)
	}
	if got := adkruntime.ScopedUserID(wsA, visID, ""); got != wsA.String()+":"+visID.String() {
		t.Fatalf("ScopedUserID fallback to visitorID = %q", got)
	}
	if got := adkruntime.ScopedUserID(uuid.Nil, uuid.Nil, ""); got != "visitor" {
		t.Fatalf("ScopedUserID zero fallback = %q, want visitor", got)
	}
}

func TestFencedTurnSessionServiceBufferingCompactionAndRedaction(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	inner := session.InMemoryService()
	wsID := uuid.New()
	convID := uuid.New()
	userID := adkruntime.ScopedUserID(wsID, uuid.Nil, "buyer-1")
	sessID := convID.String()

	fenced := adkruntime.NewFencedTurnSessionService(inner, adkruntime.DefaultAppName, userID, sessID, convID)

	// 1. Auto-created session can be retrieved and mutated in place by ADK ReloadSession compaction.
	cre, err := fenced.Create(ctx, &session.CreateRequest{
		AppName:   adkruntime.DefaultAppName,
		UserID:    userID,
		SessionID: sessID,
	})
	if err != nil {
		t.Fatalf("fenced.Create: %v", err)
	}

	userEv := &session.Event{ID: "ev-user", Timestamp: time.Now().UTC(), InvocationID: "inv-1", Author: "user"}
	userEv.Content = genai.NewContentFromText("我的订单 ORD-123 手机号 13812345678", genai.RoleUser)
	if err := fenced.AppendEvent(ctx, cre.Session, userEv); err != nil {
		t.Fatalf("AppendEvent(user): %v", err)
	}

	// Partial events must stay invisible to PendingEvents and inner FlushToInner.
	partialEv := &session.Event{ID: "ev-part", Timestamp: time.Now().UTC(), InvocationID: "inv-1", Author: adkruntime.SupportAgentName}
	partialEv.Partial = true
	partialEv.Content = genai.NewContentFromText("partial", genai.RoleModel)
	if err := fenced.AppendEvent(ctx, cre.Session, partialEv); err != nil {
		t.Fatalf("AppendEvent(partial): %v", err)
	}

	toolEv := &session.Event{ID: "ev-tool", Timestamp: time.Now().UTC(), InvocationID: "inv-1", Author: adkruntime.SupportAgentName}
	toolEv.Content = &genai.Content{
		Role:  genai.RoleModel,
		Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "query_order", Args: map[string]any{"order_id": "ORD-123"}}}},
	}
	if err := fenced.AppendEvent(ctx, cre.Session, toolEv); err != nil {
		t.Fatalf("AppendEvent(tool): %v", err)
	}

	rawModelEv := &session.Event{ID: "ev-model", Timestamp: time.Now().UTC(), InvocationID: "inv-1", Author: adkruntime.SupportAgentName}
	rawModelEv.Content = genai.NewContentFromText("原始模型输出 sk-secret1234567890", genai.RoleModel)
	if err := fenced.AppendEvent(ctx, cre.Session, rawModelEv); err != nil {
		t.Fatalf("AppendEvent(model): %v", err)
	}

	// ReplaceFinalAssistantText updates the final non-tool model reply in place.
	fenced.ReplaceFinalAssistantText("已为您核验订单 ORD-123，如有疑问请联系售后。")

	// Inner session service MUST remain untouched before FlushToInner commits.
	if _, gErr := inner.Get(ctx, &session.GetRequest{AppName: adkruntime.DefaultAppName, UserID: userID, SessionID: sessID}); gErr == nil {
		t.Fatalf("expected inner session service untouched before flush")
	}

	// ReloadSession identity & in-place compaction check.
	reloaded, err := fenced.Get(ctx, &session.GetRequest{AppName: adkruntime.DefaultAppName, UserID: userID, SessionID: sessID})
	if err != nil {
		t.Fatalf("fenced.Get: %v", err)
	}
	compactEv := &session.Event{ID: "ev-compact", Timestamp: time.Now().UTC(), InvocationID: "inv-1", Author: "compactor"}
	compactEv.Actions.Compaction = &session.EventCompaction{CompactedContent: genai.NewContentFromText("summary", genai.RoleUser)}
	if err := fenced.AppendEvent(ctx, reloaded.Session, compactEv); err != nil {
		t.Fatalf("AppendEvent(compaction): %v", err)
	}
	if reloaded.Session.Events().Len() < 4 {
		t.Fatalf("expected ReloadSession events view to reflect compaction append")
	}

	// IndexableMemoryEvents must exclude FunctionCall/compaction and apply redaction.
	redact.SetSecrets("sk-secret1234567890")
	memEvents := fenced.IndexableMemoryEvents(func(s string) string {
		return strings.ReplaceAll(s, "13812345678", "138****5678")
	})
	if len(memEvents) != 2 {
		t.Fatalf("IndexableMemoryEvents len = %d, want 2", len(memEvents))
	}
	if strings.Contains(memEvents[0].Content.Parts[0].Text, "13812345678") {
		t.Fatalf("expected IndexableMemoryEvents to redact PII, got %q", memEvents[0].Content.Parts[0].Text)
	}

	if err := fenced.FlushToInner(ctx); err != nil {
		t.Fatalf("FlushToInner: %v", err)
	}
	stored, err := inner.Get(ctx, &session.GetRequest{AppName: adkruntime.DefaultAppName, UserID: userID, SessionID: sessID})
	if err != nil || stored.Session.Events().Len() == 0 {
		t.Fatalf("expected flushed events in inner store, got err=%v", err)
	}
}

func TestPGPersistTurnEventsTxAndAppendOperatorReply(t *testing.T) {
	pool := openTestPGPool(t)
	appName := "vera_fenced_test_" + uuid.NewString()[:8]
	cleanupADKAppData(t, pool, appName)

	ctx := t.Context()
	svc := adkruntime.NewPGSessionService(pool)

	var wsID uuid.UUID
	var convID uuid.UUID
	var visID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM workspaces ORDER BY created_at LIMIT 1`).Scan(&wsID); err != nil {
		t.Skipf("no workspace row in test DB: %v", err)
	}
	convID = uuid.New()
	visID = uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO visitors (id, workspace_id, external_id, display_name)
		VALUES ($1, $2, $3, 'Test Buyer')`,
		visID, wsID, "buyer-pg-"+visID.String()[:8],
	); err != nil {
		t.Fatalf("insert visitor: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM conversations WHERE id = $1`, convID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM visitors WHERE id = $1`, visID)
	})
	if _, err := pool.Exec(ctx, `
		INSERT INTO conversations (id, workspace_id, visitor_id, status, active_adk_session_id)
		VALUES ($1, $2, $3, 'ai_handling', $4)`,
		convID, wsID, visID, convID.String(),
	); err != nil {
		t.Fatalf("insert conversation: %v", err)
	}

	userID := adkruntime.ScopedUserID(wsID, visID, "buyer-pg-"+visID.String()[:8])
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("pool.Begin: %v", err)
	}
	qtx := sqlc.New(tx)
	uEv := &session.Event{ID: uuid.NewString(), Timestamp: time.Now().UTC(), InvocationID: "inv-pg", Author: "user"}
	uEv.Content = genai.NewContentFromText("帮我查看退货进度", genai.RoleUser)
	uEv.Actions.StateDelta = map[string]any{"temp:ephemeral": "drop-me", "verified_order_ids": []string{"ORD-PG-1"}}
	aEv := &session.Event{ID: uuid.NewString(), Timestamp: time.Now().UTC().Add(time.Millisecond), InvocationID: "inv-pg", Author: adkruntime.SupportAgentName}
	aEv.Content = genai.NewContentFromText("已核验订单 ORD-PG-1。", genai.RoleModel)

	if err := svc.PersistTurnEventsTx(ctx, qtx, appName, userID, convID.String(), pgtype.UUID{Bytes: convID, Valid: true}, []*session.Event{uEv, aEv}); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("PersistTurnEventsTx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("tx.Commit: %v", err)
	}

	if err := svc.AppendOperatorReply(ctx, userID, convID.String(), convID, "王专员", "已人工为您加急补发。"); err != nil {
		t.Fatalf("AppendOperatorReply: %v", err)
	}

	var eventCount int
	var author string
	var rawPayload []byte
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM adk_events WHERE session_id = $1`, convID.String()).Scan(&eventCount); err != nil {
		t.Fatalf("count adk_events: %v", err)
	}
	if eventCount != 3 {
		t.Fatalf("adk_events count = %d, want 3", eventCount)
	}
	if err := pool.QueryRow(ctx, `SELECT author, payload FROM adk_events WHERE session_id = $1 ORDER BY event_timestamp DESC, seq DESC LIMIT 1`, convID.String()).Scan(&author, &rawPayload); err != nil {
		t.Fatalf("query latest adk_event: %v", err)
	}
	if author != adkruntime.SupportAgentName {
		t.Fatalf("operator reply event author = %q, want %q", author, adkruntime.SupportAgentName)
	}
	var parsed session.Event
	if err := json.Unmarshal(rawPayload, &parsed); err != nil || parsed.Content == nil || parsed.Content.Role != genai.RoleModel || len(parsed.Content.Parts) == 0 || !strings.Contains(parsed.Content.Parts[0].Text, "[人工坐席回复]") {
		t.Fatalf("expected [人工坐席回复] prefix in operator event payload, got %s (err=%v)", string(rawPayload), err)
	}

	// Verify session state persisted verified_order_ids without temp:ephemeral.
	var stateRaw []byte
	if err := pool.QueryRow(ctx, `SELECT state FROM adk_sessions WHERE session_id = $1`, convID.String()).Scan(&stateRaw); err != nil {
		t.Fatalf("query adk_sessions.state: %v", err)
	}
	if !strings.Contains(string(stateRaw), "ORD-PG-1") || strings.Contains(string(stateRaw), "drop-me") {
		t.Fatalf("unexpected persisted adk_sessions.state: %s", string(stateRaw))
	}
}
