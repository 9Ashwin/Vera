package boot_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/adk/v2/memory"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestSessionLifecycleRotationFenceAndADKMemoryIntegration(t *testing.T) {
	var mu sync.Mutex
	var capturedRequests []string

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			body := string(b)
			mu.Lock()
			capturedRequests = append(capturedRequests, body)
			mu.Unlock()

			reply := "您好，已收到并核实您的诉求。"
			switch {
			case strings.Contains(body, "SECRET_BEFORE_CLEAR"):
				reply = "已记下您反馈的 SECRET_BEFORE_CLEAR，我们会协助跟进。"
			case strings.Contains(body, "AFTER_CLEAR_QUERY"):
				reply = "全新上下文已开启，请问有什么可以帮您？"
			}

			var reqMap struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(b, &reqMap)

			h := make(http.Header)
			if !reqMap.Stream {
				h.Set("Content-Type", "application/json")
				respBody := mustJSON(map[string]any{
					"id": "chatcmpl-sess-life",
					"choices": []map[string]any{{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": reply,
						},
						"finish_reason": "stop",
					}},
				})
				return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(respBody))}, nil
			}

			sse := "data: " + mustJSON(map[string]any{
				"id": "chatcmpl-sess-life",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": reply},
				}},
			}) + "\n\ndata: " + mustJSON(map[string]any{
				"id": "chatcmpl-sess-life",
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": "stop",
				}},
			}) + "\n\ndata: [DONE]\n\n"
			h.Set("Content-Type", "text/event-stream")
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sse))}, nil
		}),
	}

	app := bootTestApp(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginTestAdmin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	// 1. Agent Profile catalog exposes load_memory (official ADK tool) and omits search_visitor_memory / memory_enabled.
	profList := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/agent-profiles", nil, authHdr)
	if profList.Code != http.StatusOK || !strings.Contains(profList.Body.String(), `"load_memory"`) {
		t.Fatalf("expected load_memory in tool catalog, got %d %s", profList.Code, profList.Body.String())
	}
	if strings.Contains(profList.Body.String(), `"search_visitor_memory"`) {
		t.Fatalf("legacy search_visitor_memory must not appear in tool catalog: %s", profList.Body.String())
	}
	rejectedProf := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/agent-profiles", map[string]any{
		"slug":          "legacy-tool-check",
		"name":          "Legacy Tool Rejection Check",
		"allowed_tools": []string{"search_visitor_memory"},
	}, authHdr)
	if rejectedProf.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when specifying retired search_visitor_memory, got %d %s", rejectedProf.Code, rejectedProf.Body.String())
	}

	// 2. Create visitor + conversation and execute Turn 1 + Turn 2 on persistent PGSessionService.
	buyerExtID := "buyer-sesslife-" + uuid.NewString()[:8]
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  buyerExtID,
		"display_name": "Session Lifecycle Visitor",
	}, nil)
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "ADK Session Lifecycle"}, visHdr)
	var convResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &convResp)
	convUUID := uuid.MustParse(convResp.ID)

	res1 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", map[string]any{
		"content": "SECRET_BEFORE_CLEAR 我平时顺丰收货，鞋码 42 码",
	}, visHdr)
	if res1.Code != http.StatusOK {
		t.Fatalf("turn 1 failed: %d %s", res1.Code, res1.Body.String())
	}

	res2 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", map[string]any{
		"content": "帮我看下之前的收货偏好",
	}, visHdr)
	if res2.Code != http.StatusOK {
		t.Fatalf("turn 2 failed: %d %s", res2.Code, res2.Body.String())
	}

	mu.Lock()
	lastTurn2 := ""
	if len(capturedRequests) > 0 {
		lastTurn2 = capturedRequests[len(capturedRequests)-1]
	}
	mu.Unlock()
	if !strings.Contains(lastTurn2, "SECRET_BEFORE_CLEAR") {
		t.Fatalf("expected turn 2 on same ADK session to carry turn 1 context from PGSessionService, got: %s", lastTurn2)
	}

	// 3. Verify PGMemoryService indexed clean turn content for same buyer across sessions.
	scopedUID := adkruntime.ScopedUserID(app.AuthService.DefaultWorkspaceID(), uuid.Nil, buyerExtID)
	memRes, memErr := app.ADKMemoryService.SearchMemory(context.Background(), &memory.SearchRequest{
		AppName: adkruntime.DefaultAppName,
		UserID:  scopedUID,
		Query:   "顺丰 鞋码 42",
	})
	if memErr != nil || len(memRes.Memories) == 0 {
		t.Fatalf("expected ADK PGMemoryService to recall turn memories, err=%v count=%d", memErr, len(memRes.Memories))
	}

	// 4. Verify clear-context rotates conversations.active_adk_session_id and isolates subsequent LLM turns
	// while keeping archived display messages intact in messages table.
	convBefore, err := app.ConversationService.Get(context.Background(), app.AuthService.DefaultWorkspaceID(), convUUID)
	if err != nil {
		t.Fatalf("Get conv before clear: %v", err)
	}
	clrCtx := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/clear-context", nil, authHdr)
	if clrCtx.Code != http.StatusOK {
		t.Fatalf("clear-context failed: %d %s", clrCtx.Code, clrCtx.Body.String())
	}
	convAfter, err := app.ConversationService.Get(context.Background(), app.AuthService.DefaultWorkspaceID(), convUUID)
	if err != nil {
		t.Fatalf("Get conv after clear: %v", err)
	}
	if strings.TrimSpace(convAfter.ActiveAdkSessionID) == "" || convAfter.ActiveAdkSessionID == convBefore.ActiveAdkSessionID {
		t.Fatalf("expected clear-context to rotate active_adk_session_id: before=%q after=%q", convBefore.ActiveAdkSessionID, convAfter.ActiveAdkSessionID)
	}

	mu.Lock()
	reqIdxBeforeNewTurn := len(capturedRequests)
	mu.Unlock()

	res3 := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", map[string]any{
		"content": "AFTER_CLEAR_QUERY 请问工作时间是几点？",
	}, visHdr)
	if res3.Code != http.StatusOK {
		t.Fatalf("turn 3 after clear failed: %d %s", res3.Code, res3.Body.String())
	}

	mu.Lock()
	afterReq := capturedRequests[reqIdxBeforeNewTurn]
	mu.Unlock()
	if strings.Contains(afterReq, "SECRET_BEFORE_CLEAR") {
		t.Fatalf("expected new rotated ADK session to exclude pre-clear session events, got: %s", afterReq)
	}

	var rawMsgCount int
	if err := app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE conversation_id = $1`, convUUID).Scan(&rawMsgCount); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if rawMsgCount < 6 {
		t.Fatalf("expected non-destructive clear-context to preserve archived messages (>=6), got %d", rawMsgCount)
	}

	// Verify old ADK session events remain archived in DB while new ADK session has its own events.
	var oldADKCount, newADKCount int
	_ = app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM adk_events WHERE session_id = $1`, convBefore.ActiveAdkSessionID).Scan(&oldADKCount)
	_ = app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM adk_events WHERE session_id = $1`, convAfter.ActiveAdkSessionID).Scan(&newADKCount)
	if oldADKCount == 0 || newADKCount == 0 {
		t.Fatalf("expected both archived old (%d) and rotated new (%d) adk_events", oldADKCount, newADKCount)
	}

	// 5. Verify runtimefence aborts stale writes before committing messages OR adk_events.
	staleTok, fErr := app.FenceService.Acquire(context.Background(), convAfter.WorkspaceID, convAfter.ID, "stale-run")
	if fErr != nil {
		t.Fatalf("Acquire stale fence: %v", fErr)
	}
	if _, nErr := app.FenceService.Acquire(context.Background(), convAfter.WorkspaceID, convAfter.ID, "newer-run"); nErr != nil {
		t.Fatalf("Acquire newer fence: %v", nErr)
	}
	staleEv := &session.Event{
		ID:           uuid.NewString(),
		Timestamp:    time.Now().UTC(),
		InvocationID: "stale-inv",
		Author:       adkruntime.SupportAgentName,
	}
	staleEv.Content = genai.NewContentFromText("STALE_SHOULD_NOT_COMMIT", genai.RoleModel)

	gErr := app.FenceService.GuardTx(context.Background(), staleTok, func(qtx *sqlc.Queries) error {
		if _, err := qtx.CreateMessage(context.Background(), sqlc.CreateMessageParams{
			ConversationID: convAfter.ID,
			WorkspaceID:    convAfter.WorkspaceID,
			Role:           "assistant",
			SenderID:       "assistant",
			Content:        "STALE_SHOULD_NOT_COMMIT",
			Metadata:       []byte(`{}`),
		}); err != nil {
			return err
		}
		return app.ADKSessionService.PersistTurnEventsTx(
			context.Background(),
			qtx,
			adkruntime.DefaultAppName,
			scopedUID,
			convAfter.ActiveAdkSessionID,
			pgtype.UUID{Bytes: convUUID, Valid: true},
			[]*session.Event{staleEv},
		)
	})
	if gErr == nil {
		t.Fatalf("expected GuardTx to reject preempted fence token")
	}

	var leakedCount int
	_ = app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM adk_events WHERE id = $1`, staleEv.ID).Scan(&leakedCount)
	if leakedCount != 0 {
		t.Fatalf("expected stale adk_events rolled back cleanly, found %d rows", leakedCount)
	}
}
