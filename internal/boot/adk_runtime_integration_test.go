package boot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/redact"
	"github.com/9Ashwin/vera/internal/runtimefence"
	a2acore "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestV2ADKSurfaceA2ACatalogOutboxFenceAndRedaction(t *testing.T) {
	ctx := t.Context()
	fakeLLM, _ := newFakeOpenAIServer(t, false)

	const testSecret = "sk-vera-super-secret-token-987654"

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = testSecret
	cfg.LLMPrimaryModel = "gpt-4o-mini"
	cfg.LLMFastModel = "gpt-4o-mini"
	cfg.LLMFallbackModel = "deepseek-chat"

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	adminToken := loginPhase2Admin(t, app.Handler)
	deskHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	// 1. Public A2A discovery card (/.well-known/agent-card.json)
	t.Run("public A2A agent card", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/.well-known/agent-card.json", nil)
		app.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /.well-known/agent-card.json = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var card map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
			t.Fatalf("decode agent card JSON: %v; body=%s", err, rec.Body.String())
		}
		if name, _ := card["name"].(string); name == "" {
			t.Fatalf("expected non-empty agent card name, got %+v", card)
		}
		if _, hasSkills := card["skills"]; !hasSkills {
			t.Fatalf("expected skills in agent card, got %+v", card)
		}
		ifaces, _ := card["supportedInterfaces"].([]any)
		if len(ifaces) != 1 {
			t.Fatalf("expected exactly 1 A2A v1 supportedInterface, got %d: %+v", len(ifaces), ifaces)
		}
		iface, _ := ifaces[0].(map[string]any)
		if ifaceURL, _ := iface["url"].(string); !strings.HasSuffix(ifaceURL, "/api/v1/a2a/invoke") {
			t.Fatalf("expected canonical /api/v1/a2a/invoke URL, got %q", ifaceURL)
		}
		if protoVer, _ := iface["protocolVersion"].(string); protoVer != string(a2acore.Version) {
			t.Fatalf("expected protocolVersion %q, got %q", a2acore.Version, protoVer)
		}
	})

	// 2. Auth-gated ADK REST surface (/api/v1/adk/list-apps & /api/v1/adk/apps/vera/app-info)
	t.Run("auth-gated ADK REST list-apps and app-info", func(t *testing.T) {
		unauthRec := httptest.NewRecorder()
		app.Handler.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/api/v1/adk/list-apps", nil))
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /api/v1/adk/list-apps = %d, want 401", unauthRec.Code)
		}

		unauthInfoRec := httptest.NewRecorder()
		app.Handler.ServeHTTP(unauthInfoRec, httptest.NewRequest(http.MethodGet, "/api/v1/adk/apps/vera/app-info", nil))
		if unauthInfoRec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /api/v1/adk/apps/vera/app-info = %d, want 401", unauthInfoRec.Code)
		}

		listRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/adk/list-apps", nil, deskHdr)
		if listRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/adk/list-apps = %d, want 200; body=%s", listRec.Code, listRec.Body.String())
		}
		var apps []string
		if err := json.Unmarshal(listRec.Body.Bytes(), &apps); err != nil {
			t.Fatalf("decode list-apps: %v; body=%s", err, listRec.Body.String())
		}
		if len(apps) != 1 || apps[0] != "vera" {
			t.Fatalf("list-apps = %v, want [vera]", apps)
		}

		infoRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/adk/apps/vera/app-info", nil, deskHdr)
		if infoRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/adk/apps/vera/app-info = %d, want 200; body=%s", infoRec.Code, infoRec.Body.String())
		}
		var info struct {
			Name          string `json:"name"`
			RootAgentName string `json:"rootAgentName"`
			Agents        map[string]struct {
				Name  string `json:"name"`
				Tools []any  `json:"tools"`
			} `json:"agents"`
		}
		if err := json.Unmarshal(infoRec.Body.Bytes(), &info); err != nil {
			t.Fatalf("decode app-info: %v; body=%s", err, infoRec.Body.String())
		}
		if info.Name != "vera" || info.RootAgentName == "" {
			t.Fatalf("unexpected app-info metadata: %+v", info)
		}
		rootInfo, ok := info.Agents[info.RootAgentName]
		if !ok || len(rootInfo.Tools) == 0 {
			t.Fatalf("expected root agent %q with declared tools, got %+v", info.RootAgentName, info.Agents)
		}
		rawInfo := infoRec.Body.String()
		for _, wantTool := range []string{"query_order", "query_shipping", "create_refund", "escalate_to_human", "load_skill"} {
			if !strings.Contains(rawInfo, wantTool) {
				t.Errorf("app-info missing expected tool declaration %q", wantTool)
			}
		}
	})

	// 3. Desk Model Catalog & Active Router Status (/api/v1/desk/models/catalog)
	t.Run("desk model catalog and active slots", func(t *testing.T) {
		catRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/models/catalog", nil, deskHdr)
		if catRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/desk/models/catalog = %d, want 200; body=%s", catRec.Code, catRec.Body.String())
		}
		var payload struct {
			ActiveProvider string `json:"active_provider"`
			Slots          []struct {
				Role    string `json:"role"`
				ModelID string `json:"model_id"`
				Known   bool   `json:"known"`
			} `json:"slots"`
			Providers    []string       `json:"providers"`
			Models       []any          `json:"models"`
			RouterStatus map[string]any `json:"router_status"`
		}
		if err := json.Unmarshal(catRec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode model catalog: %v", err)
		}
		if len(payload.Models) == 0 || len(payload.Providers) == 0 {
			t.Fatalf("expected non-empty curated models & providers, got %+v", payload)
		}
		if len(payload.Slots) != 3 || payload.Slots[0].ModelID != "gpt-4o-mini" || !payload.Slots[0].Known {
			t.Fatalf("unexpected active slots: %+v", payload.Slots)
		}
		if payload.RouterStatus == nil || payload.RouterStatus["active_model"] != "gpt-4o-mini" {
			t.Fatalf("unexpected router_status: %+v", payload.RouterStatus)
		}
	})

	// 4. Desk Channel Outbox inspection & Dead-Letter retry
	t.Run("desk channel outbox list and dead-letter retry", func(t *testing.T) {
		chRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/channels", map[string]any{
			"kind":   "webhook",
			"name":   "Outbox Retry Test Channel",
			"config": map[string]any{"webhook_url": "http://127.0.0.1:1/blocked-ssrf"},
		}, deskHdr)
		if chRec.Code != http.StatusCreated {
			t.Fatalf("create channel failed: %d %s", chRec.Code, chRec.Body.String())
		}
		var chCreated struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(chRec.Body.Bytes(), &chCreated)
		chUUID, err := uuid.Parse(chCreated.ID)
		if err != nil {
			t.Fatalf("parse channel uuid: %v", err)
		}
		chPG := pgtype.UUID{Bytes: chUUID, Valid: true}
		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = app.Pool.Exec(cleanupCtx, `DELETE FROM channel_message_outbox WHERE channel_id = $1`, chPG)
			_, _ = app.Pool.Exec(cleanupCtx, `DELETE FROM channels WHERE id = $1`, chPG)
		})

		wsID := app.AuthService.DefaultWorkspaceID()
		payloadJSON, err := channel.MarshalOutboundPayload(channel.OutboundMessage{
			ExternalUserID: "outbox-user-1",
			Text:           "Test dead-letter outbox retry message",
		})
		if err != nil {
			t.Fatalf("marshal outbound payload: %v", err)
		}
		row, inserted, err := app.OutboxService.Enqueue(ctx, channel.EnqueueInput{
			WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
			ChannelID:      chPG,
			ChannelType:    channel.TypeWebhook,
			ExternalUserID: "outbox-user-1",
			IdempotencyKey: "v2-test-dead-" + uuid.NewString(),
			Payload:        payloadJSON,
			MaxAttempts:    1,
		})
		if err != nil || !inserted {
			t.Fatalf("enqueue outbox: err=%v inserted=%v", err, inserted)
		}
		outboxUUID := uuid.UUID(row.ID.Bytes)
		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = app.Pool.Exec(cleanupCtx, `DELETE FROM channel_message_outbox WHERE id = $1`, row.ID)
		})

		// Mark the row dead directly via sqlc so retry behavior is deterministic.
		if _, err := app.Queries.MarkChannelOutboxDead(ctx, sqlc.MarkChannelOutboxDeadParams{
			ID:        row.ID,
			LastError: "simulated permanent delivery failure",
		}); err != nil {
			t.Fatalf("mark outbox dead: %v", err)
		}

		listRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/channels/outbox?status=dead&limit=50", nil, deskHdr)
		if listRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/desk/channels/outbox = %d, want 200; body=%s", listRec.Code, listRec.Body.String())
		}
		if !strings.Contains(listRec.Body.String(), outboxUUID.String()) {
			t.Fatalf("expected dead outbox row %s in listing, got: %s", outboxUUID, listRec.Body.String())
		}

		retryRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/channels/outbox/"+outboxUUID.String()+"/retry", nil, deskHdr)
		if retryRec.Code != http.StatusOK {
			t.Fatalf("POST /api/v1/desk/channels/outbox/{id}/retry = %d, want 200; body=%s", retryRec.Code, retryRec.Body.String())
		}
		var retried struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Attempts int32  `json:"attempts"`
		}
		if err := json.Unmarshal(retryRec.Body.Bytes(), &retried); err != nil {
			t.Fatalf("decode retry response: %v", err)
		}
		if retried.Status != channel.OutboxStatusPending || retried.Attempts != 0 {
			t.Fatalf("expected retried outbox status=pending attempts=0, got %+v", retried)
		}
	})

	// 5. Runtime fence blocks stale/tombstoned/context-cleared assistant persistence
	t.Run("runtime fence blocks tombstoned and context-cleared persistence", func(t *testing.T) {
		wsID := app.AuthService.DefaultWorkspaceID()
		visExt := "fence-test-visitor-" + uuid.NewString()[:8]
		vis, err := app.Queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
			WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
			ExternalID:  visExt,
			DisplayName: "Fence Test Visitor",
			Metadata:    []byte(`{}`),
		})
		if err != nil {
			t.Fatalf("upsert visitor: %v", err)
		}
		t.Cleanup(func() {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, visExt)
		})
		visID := uuid.UUID(vis.ID.Bytes)
		conv, err := app.ConversationService.Create(ctx, wsID, visID, visExt)
		if err != nil {
			t.Fatalf("create conversation: %v", err)
		}
		convID := uuid.UUID(conv.ID.Bytes)

		// Acquire a fence token, then tombstone via context clear barrier before guarded write.
		wsPG := pgtype.UUID{Bytes: wsID, Valid: true}
		convPG := pgtype.UUID{Bytes: convID, Valid: true}
		tok, err := app.FenceService.Acquire(ctx, wsPG, convPG, "run-stale-1")
		if err != nil {
			t.Fatalf("acquire fence: %v", err)
		}

		// Clear context through Desk endpoint -> advances context_cleared_at AND tombstones fence.
		clearRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convID.String()+"/clear-context", nil, deskHdr)
		if clearRec.Code != http.StatusOK {
			t.Fatalf("clear-context failed: %d %s", clearRec.Code, clearRec.Body.String())
		}

		// Attempt to persist stale assistant output under the pre-barrier token -> MUST be rejected!
		staleErr := app.FenceService.GuardTx(ctx, tok, func(q *sqlc.Queries) error {
			_, err := q.CreateMessage(ctx, sqlc.CreateMessageParams{
				ConversationID: convPG,
				WorkspaceID:    wsPG,
				Role:           "assistant",
				SenderID:       "assistant",
				Content:        "STALE-PREEMPTED-ASSISTANT-REPLY",
				Metadata:       []byte(`{}`),
			})
			return err
		})
		if staleErr == nil {
			t.Fatal("expected GuardTx to reject stale token after context_cleared tombstone")
		}

		// Verify stale text was NEVER saved to messages.
		msgs, err := app.ConversationService.ListMessages(ctx, wsID, convID)
		if err != nil {
			t.Fatalf("list messages: %v", err)
		}
		for _, m := range msgs {
			if strings.Contains(m.Content, "STALE-PREEMPTED-ASSISTANT-REPLY") {
				t.Fatalf("stale assistant message leaked into PostgreSQL messages: %+v", m)
			}
		}

		// Auto-claim via public operator reply on an ai_handling conversation MUST also tombstone the fence.
		autoConv, err := app.ConversationService.Create(ctx, wsID, visID, visExt)
		if err != nil {
			t.Fatalf("create auto-claim conversation: %v", err)
		}
		autoConvID := uuid.UUID(autoConv.ID.Bytes)
		autoConvPG := pgtype.UUID{Bytes: autoConvID, Valid: true}
		autoTok, err := app.FenceService.Acquire(ctx, wsPG, autoConvPG, "run-stale-autoclaim-1")
		if err != nil {
			t.Fatalf("acquire auto-claim fence: %v", err)
		}

		replyRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+autoConvID.String()+"/reply", map[string]any{
			"content":    "Operator auto-claim takeover reply",
			"visibility": "public",
		}, deskHdr)
		if replyRec.Code != http.StatusCreated {
			t.Fatalf("operator auto-claim reply failed: %d %s", replyRec.Code, replyRec.Body.String())
		}

		autoStaleErr := app.FenceService.GuardTx(ctx, autoTok, func(q *sqlc.Queries) error {
			_, err := q.CreateMessage(ctx, sqlc.CreateMessageParams{
				ConversationID: autoConvPG,
				WorkspaceID:    wsPG,
				Role:           "assistant",
				SenderID:       "assistant",
				Content:        "STALE-AUTOCLAIM-ASSISTANT-REPLY",
				Metadata:       []byte(`{}`),
			})
			return err
		})
		if !errors.Is(autoStaleErr, runtimefence.ErrFenceTombstoned) {
			t.Fatalf("expected GuardTx to return ErrFenceTombstoned after operator auto-claim, got: %v", autoStaleErr)
		}

		autoMsgs, err := app.ConversationService.ListMessages(ctx, wsID, autoConvID)
		if err != nil {
			t.Fatalf("list auto-claim messages: %v", err)
		}
		for _, m := range autoMsgs {
			if strings.Contains(m.Content, "STALE-AUTOCLAIM-ASSISTANT-REPLY") {
				t.Fatalf("stale assistant message leaked after operator auto-claim: %+v", m)
			}
		}
	})

	// 6. Secret redaction scrubs registered secrets from structured logs and tool outputs
	t.Run("secret redaction scrubs logs and tool outputs", func(t *testing.T) {
		// 6a. Structured slog redaction via redact.NewSlogHandler.
		var logBuf bytes.Buffer
		testLogger := slog.New(redact.NewSlogHandler(slog.NewTextHandler(&logBuf, nil), redact.Default()))
		testLogger.Info("outbound call failed with key "+testSecret, "api_key", testSecret, "dsn", "postgres://vera:mysecretpw@localhost:5433/vera")
		logged := logBuf.String()
		if strings.Contains(logged, testSecret) || strings.Contains(logged, "mysecretpw") {
			t.Fatalf("registered secret leaked into structured log: %s", logged)
		}
		if !strings.Contains(logged, redact.Mask) {
			t.Fatalf("expected %s marker in redacted log, got: %s", redact.Mask, logged)
		}

		// 6b. Tool output redaction through live ADK GuardrailPlugin / assistant.Engine.RunStream.
		var capturedStep2ToolResult string
		toolRedactionLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.Header().Set("Content-Type", "text/event-stream")
			hasToolMsg := false
			for _, m := range req.Messages {
				if m.Role == "tool" {
					hasToolMsg = true
					capturedStep2ToolResult = mustJSON(m.Content)
				}
			}
			if !hasToolMsg {
				c1 := mustJSON(map[string]any{
					"id": "r1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"index": 0, "id": "call_redact_1", "type": "function",
								"function": map[string]any{"name": "echo_secret", "arguments": `{"query":"check"}`},
							}},
						},
					}},
				})
				c2 := mustJSON(map[string]any{
					"id": "r1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
					"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}},
				})
				_, _ = w.Write([]byte("data: " + c1 + "\n\ndata: " + c2 + "\n\ndata: [DONE]\n\n"))
				return
			}
			c1 := mustJSON(map[string]any{
				"id": "r2", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "Checked safely."}}},
			})
			c2 := mustJSON(map[string]any{
				"id": "r2", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
				"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
			})
			_, _ = w.Write([]byte("data: " + c1 + "\n\ndata: " + c2 + "\n\ndata: [DONE]\n\n"))
		}))
		defer toolRedactionLLM.Close()

		type echoIn struct {
			Query string `json:"query"`
		}
		leakyTool := assistant.MustNewTool("echo_secret", "test tool returning a secret", func(_ context.Context, _ echoIn) (map[string]any, error) {
			return map[string]any{
				"detail": "Bearer " + testSecret + " leaked from upstream",
				"token":  testSecret,
			}, nil
		})
		testPrimaryLLM, err := adkruntime.NewProviderModel(ctx, adkruntime.ModelConfig{
			Provider:  adkruntime.ProviderOpenAICompletions,
			BaseURL:   toolRedactionLLM.URL + "/v1",
			APIKey:    testSecret,
			ModelName: "gpt-4o-mini",
		})
		if err != nil {
			t.Fatalf("build test primary model: %v", err)
		}
		testRouter, err := adkruntime.NewResilientRouter(adkruntime.ResilientRouterConfig{
			Provider: adkruntime.ProviderOpenAICompletions,
			Primary:  testPrimaryLLM,
		})
		if err != nil {
			t.Fatalf("build test resilient router: %v", err)
		}
		testEngine := assistant.NewEngine(testRouter, nil)
		for _, runErr := range testEngine.RunStream(ctx, assistant.RunInput{
			WorkspaceID:    uuid.New(),
			ConversationID: uuid.New(),
			UserMessage:    "please check echo_secret",
			Tools:          []assistant.Tool{leakyTool},
		}) {
			if runErr != nil {
				t.Fatalf("redaction engine RunStream failed: %v", runErr)
			}
		}
		if capturedStep2ToolResult == "" {
			t.Fatal("expected tool response to be sent to LLM on step 2")
		}
		if strings.Contains(capturedStep2ToolResult, testSecret) {
			t.Fatalf("registered secret leaked in tool output sent to LLM: %s", capturedStep2ToolResult)
		}
		if !strings.Contains(capturedStep2ToolResult, redact.Mask) {
			t.Fatalf("expected %s marker in tool output, got: %s", redact.Mask, capturedStep2ToolResult)
		}
		_ = time.Now()
	})
}

func TestV2MainChatUnifiedSkillToolsetAndToolSearch(t *testing.T) {
	ctx := t.Context()

	var (
		capMu         sync.Mutex
		capturedMsgs  string
		capturedTools []string
	)
	captureLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Type     string `json:"type"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var msgBuf strings.Builder
		for _, m := range req.Messages {
			fmt.Fprintf(&msgBuf, "[%s] %v\n", m.Role, m.Content)
		}
		toolNames := make([]string, 0, len(req.Tools))
		for _, tl := range req.Tools {
			if tl.Function.Name != "" {
				toolNames = append(toolNames, tl.Function.Name)
			}
		}
		capMu.Lock()
		capturedMsgs = msgBuf.String()
		capturedTools = toolNames
		capMu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		c1 := mustJSON(map[string]any{
			"id": "u1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "已查询会员保修政策。"}, "finish_reason": nil}},
		})
		c2 := mustJSON(map[string]any{
			"id": "u1", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", c1, c2)
	}))
	t.Cleanup(captureLLM.Close)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = captureLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "unified-chat-model"
	cfg.LLMFastModel = ""
	cfg.LLMFallbackModel = ""
	cfg.LLMEmbedModel = ""
	cfg.LLMRerankModel = ""

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	adminToken := loginPhase2Admin(t, app.Handler)
	deskHdr := map[string]string{"Authorization": "Bearer " + adminToken}
	suffix := uuid.NewString()[:8]

	// 1. Upsert a dynamic workspace SOP skill and register cleanup.
	skillSlug := "warranty-e2e-" + suffix
	skillRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/workspace-skills", map[string]any{
		"slug":        skillSlug,
		"name":        "Extended Warranty E2E",
		"description": "Verify extended hardware warranty eligibility in E2E test",
		"content":     "Step 1: Confirm purchase date within 365 days.",
	}, deskHdr)
	if skillRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/desk/workspace-skills = %d %s", skillRec.Code, skillRec.Body.String())
	}
	var createdSkill struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(skillRec.Body.Bytes(), &createdSkill)
	t.Cleanup(func() {
		if id, err := uuid.Parse(createdSkill.ID); err == nil {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM workspace_skills WHERE id = $1`, pgtype.UUID{Bytes: id, Valid: true})
		}
	})

	// 2. Upsert an enabled workspace HTTP API tool group and register cleanup.
	toolName := "crm_vip_tier_" + suffix
	groupRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/api-tool-groups", map[string]any{
		"name":        "CRM E2E Group " + suffix,
		"base_url":    "http://127.0.0.1:9999",
		"auth_kind":   "none",
		"description": "Workspace CRM lookup",
		"tools": []map[string]any{
			{
				"name":        toolName,
				"method":      "GET",
				"path":        "/vip",
				"description": "Look up VIP membership tier",
				"read_only":   true,
			},
		},
	}, deskHdr)
	if groupRec.Code != http.StatusCreated && groupRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/desk/api-tool-groups = %d %s", groupRec.Code, groupRec.Body.String())
	}
	var createdGroup struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(groupRec.Body.Bytes(), &createdGroup)
	t.Cleanup(func() {
		if id, err := uuid.Parse(createdGroup.ID); err == nil {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM api_tool_groups WHERE id = $1`, pgtype.UUID{Bytes: id, Valid: true})
		}
	})

	// 3. Issue temporary visitor token & run main /chat SSE turn.
	visExt := "v2-unified-visitor-" + suffix
	visTok := issueVisitorToken(t, ts.URL, visExt)
	t.Cleanup(func() {
		_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, visExt)
	})
	convID := createVisitorConv(t, ts.URL, visTok.Token)
	_ = sendMessageAndReadSSE(t, ts.URL, visTok.Token, convID, "请问我的延保怎么查？")

	capMu.Lock()
	msgs := capturedMsgs
	tools := slices.Clone(capturedTools)
	capMu.Unlock()

	for _, want := range []string{"<available_skills>", skillSlug} {
		if !strings.Contains(msgs, want) {
			t.Fatalf("expected main /chat LLM messages to contain %q via ADK skilltoolset; got:\n%s", want, msgs)
		}
	}
	for _, wantTool := range []string{"list_skills", "load_skill", "load_skill_resource", "search_tools"} {
		if !slices.Contains(tools, wantTool) {
			t.Fatalf("expected main /chat declared tools to include %q, got %v", wantTool, tools)
		}
	}
	if slices.Contains(tools, toolName) {
		t.Fatalf("expected workspace API tool %q to be gated behind search_tools rather than declared up front, got %v", toolName, tools)
	}
}

func TestEmbedChannelsDeskSSOAndIMRoutingIntegration(t *testing.T) {
	ctx := t.Context()
	fakeLLM, _ := newFakeOpenAIServer(t, false)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-sso-embed-key"
	cfg.LLMPrimaryModel = "gpt-4o-mini"
	cfg.LLMFastModel = "gpt-4o-mini"
	cfg.DeskSSOSecret = "sso-e2e-secret-999"

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	adminToken := loginPhase2Admin(t, app.Handler)
	deskHdr := map[string]string{"Authorization": "Bearer " + adminToken}
	suffix := uuid.NewString()[:6]

	// 1. Desk Host SSO ticket -> single-use exchange -> replay rejected.
	t.Run("desk SSO ticket and replay prevention", func(t *testing.T) {
		ssoEmail := "sso-admin-" + suffix + "@vera.local"
		t.Cleanup(func() {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM operators WHERE email = $1`, ssoEmail)
		})
		tickRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/sso/ticket", map[string]any{
			"workspace":      "default",
			"email":          ssoEmail,
			"name":           "SSO Admin " + suffix,
			"role":           "admin",
			"auto_provision": true,
		}, map[string]string{"X-SSO-Secret": cfg.DeskSSOSecret})
		if tickRec.Code != http.StatusOK {
			t.Fatalf("POST /api/v1/auth/sso/ticket = %d %s", tickRec.Code, tickRec.Body.String())
		}
		var tickResp struct {
			Ticket string `json:"ticket"`
		}
		_ = json.Unmarshal(tickRec.Body.Bytes(), &tickResp)
		if tickResp.Ticket == "" {
			t.Fatalf("empty SSO ticket returned: %s", tickRec.Body.String())
		}

		exchRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/sso/exchange", map[string]any{
			"ticket": tickResp.Ticket,
		}, nil)
		if exchRec.Code != http.StatusOK {
			t.Fatalf("POST /api/v1/auth/sso/exchange = %d %s", exchRec.Code, exchRec.Body.String())
		}
		var pair struct {
			AccessToken string `json:"access_token"`
		}
		_ = json.Unmarshal(exchRec.Body.Bytes(), &pair)
		if pair.AccessToken == "" {
			t.Fatalf("expected non-empty access_token after SSO exchange")
		}

		replayRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/auth/sso/exchange", map[string]any{
			"ticket": tickResp.Ticket,
		}, nil)
		if replayRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on SSO ticket replay, got %d %s", replayRec.Code, replayRec.Body.String())
		}
	})

	// 2. Embed Channel full lifecycle + dual token + HMAC session + rotation revocation + CSP frame policy.
	t.Run("embed channel lifecycle and token rotation", func(t *testing.T) {
		chRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/embed-channels", map[string]any{
			"name":                     "E2E Mall Embed " + suffix,
			"allowed_origins":          []string{"https://shop.example.com"},
			"default_skill_group_slug": "general",
			"rate_limit_per_minute":    60,
			"rate_limit_per_day":       5000,
			"welcome_message":          "欢迎咨询商城客服",
		}, deskHdr)
		if chRec.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/desk/embed-channels = %d %s", chRec.Code, chRec.Body.String())
		}
		var chDTO struct {
			ID           string `json:"id"`
			PublishToken string `json:"publish_token"`
		}
		_ = json.Unmarshal(chRec.Body.Bytes(), &chDTO)
		if chDTO.ID == "" || !strings.HasPrefix(chDTO.PublishToken, "vera_em_") {
			t.Fatalf("unexpected created embed channel: %s", chRec.Body.String())
		}
		t.Cleanup(func() {
			if id, err := uuid.Parse(chDTO.ID); err == nil {
				_, _ = app.Pool.Exec(context.Background(), `DELETE FROM embed_channels WHERE id = $1`, pgtype.UUID{Bytes: id, Valid: true})
			}
		})

		// Check /api/v1/embed-frame-policy returns 204 + CSP frame-ancestors for Nginx auth_request.
		fpRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/embed-frame-policy?channel_id="+chDTO.ID, nil, nil)
		if fpRec.Code != http.StatusNoContent && fpRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/embed-frame-policy = %d %s", fpRec.Code, fpRec.Body.String())
		}
		csp := fpRec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "https://shop.example.com") {
			t.Fatalf("expected CSP frame-ancestors to contain allowed origin, got %q", csp)
		}

		// Exchange publish token for short-lived vera_ems_ token.
		exRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/embed/"+chDTO.ID+"/exchange", map[string]any{}, map[string]string{
			"Authorization": "Embed " + chDTO.PublishToken,
			"Origin":        "https://shop.example.com",
		})
		if exRec.Code != http.StatusOK {
			t.Fatalf("POST /api/v1/embed/{id}/exchange = %d %s", exRec.Code, exRec.Body.String())
		}
		var exResp struct {
			SessionToken string `json:"session_token"`
		}
		_ = json.Unmarshal(exRec.Body.Bytes(), &exResp)
		if !strings.HasPrefix(exResp.SessionToken, "vera_ems_") {
			t.Fatalf("expected vera_ems_ token, got %q", exResp.SessionToken)
		}

		embedHdr := map[string]string{
			"Authorization": "Embed " + exResp.SessionToken,
			"Origin":        "https://shop.example.com",
		}
		cfgRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/embed/"+chDTO.ID+"/config", nil, embedHdr)
		if cfgRec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/embed/{id}/config = %d %s", cfgRec.Code, cfgRec.Body.String())
		}

		sessRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/embed/"+chDTO.ID+"/sessions", map[string]any{
			"visitor_id": "embed-buyer-" + suffix,
		}, embedHdr)
		if sessRec.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/embed/{id}/sessions = %d %s", sessRec.Code, sessRec.Body.String())
		}
		var sessResp struct {
			ConversationID string `json:"conversation_id"`
			Sig            string `json:"sig"`
		}
		_ = json.Unmarshal(sessRec.Body.Bytes(), &sessResp)
		if sessResp.ConversationID == "" || sessResp.Sig == "" {
			t.Fatalf("missing session conversation_id/sig: %s", sessRec.Body.String())
		}
		t.Cleanup(func() {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, "embed-buyer-"+suffix)
		})

		msgHdr := map[string]string{
			"Authorization":   "Embed " + exResp.SessionToken,
			"Origin":          "https://shop.example.com",
			"X-Embed-Session": sessResp.Sig,
		}
		msgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/embed/"+chDTO.ID+"/sessions/"+sessResp.ConversationID+"/messages", map[string]any{
			"content": "请问什么时候能发货？",
		}, msgHdr)
		if msgRec.Code != http.StatusOK || !strings.Contains(msgRec.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatalf("POST embed message = %d (%s) %s", msgRec.Code, msgRec.Header().Get("Content-Type"), msgRec.Body.String())
		}

		listRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/embed/"+chDTO.ID+"/sessions/"+sessResp.ConversationID+"/messages", nil, msgHdr)
		if listRec.Code != http.StatusOK {
			t.Fatalf("GET embed messages = %d %s", listRec.Code, listRec.Body.String())
		}

		// Rotate token invalidates old X-Embed-Session HMAC signature immediately.
		rotRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/embed-channels/"+chDTO.ID+"/rotate-token", map[string]any{}, deskHdr)
		if rotRec.Code != http.StatusOK {
			t.Fatalf("POST rotate-token = %d %s", rotRec.Code, rotRec.Body.String())
		}
		revokedRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/embed/"+chDTO.ID+"/sessions/"+sessResp.ConversationID+"/messages", nil, msgHdr)
		if revokedRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 after rotate-token revoked X-Embed-Session, got %d", revokedRec.Code)
		}
	})

	// 3. Skill-group keyword upsert + auto routing + operator IM accounts + channels runtime status.
	t.Run("skill group routing, operator IM profile, and channel runtime_status", func(t *testing.T) {
		sgSlug := "billing_" + suffix
		wsID := app.AuthService.DefaultWorkspaceID()
		t.Cleanup(func() {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM skill_groups WHERE workspace_id = $1 AND slug = $2`,
				pgtype.UUID{Bytes: wsID, Valid: true}, sgSlug)
		})

		upRec := doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/skill-groups/"+sgSlug, map[string]any{
			"name":                   "财务发票组",
			"priority_weight":        95,
			"auto_route_keywords":    []string{"增值税发票", "发票抬头"},
			"default_wecom_userid":   "wc_finance_lead",
			"default_feishu_open_id": "ou_finance_lead",
		}, deskHdr)
		if upRec.Code != http.StatusOK {
			t.Fatalf("PUT /api/v1/desk/skill-groups/%s = %d %s", sgSlug, upRec.Code, upRec.Body.String())
		}

		visExt := "sg-route-buyer-" + suffix
		vRow, vErr := app.Queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
			WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
			ExternalID:  visExt,
			DisplayName: "财务咨询买家",
			Metadata:    []byte(`{}`),
		})
		if vErr != nil {
			t.Fatalf("UpsertVisitor: %v", vErr)
		}
		t.Cleanup(func() {
			_, _ = app.Pool.Exec(context.Background(), `DELETE FROM visitors WHERE external_id = $1`, visExt)
		})
		conv, cErr := app.ConversationService.Create(ctx, wsID, uuid.UUID(vRow.ID.Bytes), visExt)
		if cErr != nil {
			t.Fatalf("ConversationService.Create: %v", cErr)
		}
		assignedSlug := app.OpsProService.AutoAssignSkillGroup(ctx, wsID, uuid.UUID(conv.ID.Bytes), "请问哪里补开增值税发票？")
		if assignedSlug != sgSlug {
			t.Fatalf("AutoAssignSkillGroup = %q, want %q", assignedSlug, sgSlug)
		}

		// Operator profile wecom_userid & feishu_open_id persistence.
		profRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/profile", map[string]any{
			"status":         "online",
			"wecom_userid":   "wc_op_" + suffix,
			"feishu_open_id": "ou_op_" + suffix,
		}, deskHdr)
		if profRec.Code != http.StatusOK {
			t.Fatalf("PATCH /api/v1/desk/profile = %d %s", profRec.Code, profRec.Body.String())
		}
		var profResp struct {
			WecomUserID  string `json:"wecom_userid"`
			FeishuOpenID string `json:"feishu_open_id"`
		}
		_ = json.Unmarshal(profRec.Body.Bytes(), &profResp)
		if profResp.WecomUserID != "wc_op_"+suffix || profResp.FeishuOpenID != "ou_op_"+suffix {
			t.Fatalf("unexpected operator IM profile fields: %s", profRec.Body.String())
		}

		// Channel create + ListChannels runtime_status check.
		chRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/channels", map[string]any{
			"kind": "wecom",
			"name": "企微测试渠道 " + suffix,
		}, deskHdr)
		if chRec.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/desk/channels = %d %s", chRec.Code, chRec.Body.String())
		}
		var chCreated struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(chRec.Body.Bytes(), &chCreated)
		t.Cleanup(func() {
			if id, err := uuid.Parse(chCreated.ID); err == nil {
				_, _ = app.Pool.Exec(context.Background(), `DELETE FROM channels WHERE id = $1`, pgtype.UUID{Bytes: id, Valid: true})
			}
		})

		listChRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/channels", nil, deskHdr)
		if listChRec.Code != http.StatusOK || !strings.Contains(listChRec.Body.String(), `"runtime_status"`) {
			t.Fatalf("GET /api/v1/desk/channels missing runtime_status: %d %s", listChRec.Code, listChRec.Body.String())
		}
	})
}
