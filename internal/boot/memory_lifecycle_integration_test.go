package boot_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestMemoryV2AndCompactionLifecycleIntegration(t *testing.T) {
	var mu sync.Mutex
	var extractorCalls int
	var compactorCalls int

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			body := string(b)

			var reply string
			switch {
			case strings.Contains(body, "memory curator"):
				mu.Lock()
				extractorCalls++
				mu.Unlock()
				reply = `{"operations":[{"action":"add","category":"profile","tier":"stable","memory_key":"shoe_size","content":"常穿 42 码运动鞋","certainty":"stated"},{"action":"add","category":"preference","tier":"ephemeral","memory_key":"","content":"可能希望周末快递上门","certainty":"inferred"}]}`
			case strings.Contains(body, "conversation checkpoint"):
				mu.Lock()
				compactorCalls++
				mu.Unlock()
				reply = "- Verified order ORD-8801 replacement request."
			default:
				reply = "您好，我已参考您的信息并为您核实。"
			}

			var reqMap struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(b, &reqMap)

			h := make(http.Header)
			if !reqMap.Stream {
				h.Set("Content-Type", "application/json")
				respBody := mustJSON(map[string]any{
					"id": "chatcmpl-mem2",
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
				"id": "chatcmpl-mem2",
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": reply},
				}},
			}) + "\n\ndata: " + mustJSON(map[string]any{
				"id": "chatcmpl-mem2",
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

	app := bootPhase2App(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginPhase2Admin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}

	// 1. Workspace memory settings update (delay=0 for immediate worker test).
	getSet := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/settings", nil, authHdr)
	if getSet.Code != http.StatusOK || !strings.Contains(getSet.Body.String(), `"memory_mode":"auto"`) {
		t.Fatalf("expected default memory_mode=auto in settings, got %d %s", getSet.Code, getSet.Body.String())
	}
	var setWrap struct {
		Settings struct {
			BrandName                 string   `json:"brand_name"`
			PrimaryColor              string   `json:"primary_color"`
			WelcomeMessage            string   `json:"welcome_message"`
			QuickPrompts              []string `json:"quick_prompts"`
			RefundAutoLimitCNY        int32    `json:"refund_auto_limit_cny"`
			WidgetEnabled             bool     `json:"widget_enabled"`
			WidgetPosition            string   `json:"widget_position"`
			MemoryMode                string   `json:"memory_mode"`
			MemoryExtractDelaySeconds int32    `json:"memory_extract_delay_seconds"`
			MemoryVectorRecall        bool     `json:"memory_vector_recall"`
			MemoryInstructions        string   `json:"memory_instructions"`
		} `json:"settings"`
	}
	_ = json.Unmarshal(getSet.Body.Bytes(), &setWrap)
	t.Cleanup(func() {
		delay := setWrap.Settings.MemoryExtractDelaySeconds
		if delay == 0 {
			delay = 60
		}
		_ = doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/settings", map[string]any{
			"brand_name":                   setWrap.Settings.BrandName,
			"primary_color":                setWrap.Settings.PrimaryColor,
			"welcome_message":              setWrap.Settings.WelcomeMessage,
			"quick_prompts":                setWrap.Settings.QuickPrompts,
			"refund_auto_limit_cny":        setWrap.Settings.RefundAutoLimitCNY,
			"widget_enabled":               setWrap.Settings.WidgetEnabled,
			"widget_position":              setWrap.Settings.WidgetPosition,
			"memory_mode":                  setWrap.Settings.MemoryMode,
			"memory_extract_delay_seconds": delay,
			"memory_vector_recall":         setWrap.Settings.MemoryVectorRecall,
			"memory_instructions":          setWrap.Settings.MemoryInstructions,
		}, authHdr)
	})
	putSet := doJSON(t, app.Handler, http.MethodPut, "/api/v1/desk/settings", map[string]any{
		"brand_name":                   setWrap.Settings.BrandName,
		"primary_color":                setWrap.Settings.PrimaryColor,
		"welcome_message":              setWrap.Settings.WelcomeMessage,
		"quick_prompts":                setWrap.Settings.QuickPrompts,
		"refund_auto_limit_cny":        setWrap.Settings.RefundAutoLimitCNY,
		"widget_enabled":               setWrap.Settings.WidgetEnabled,
		"widget_position":              setWrap.Settings.WidgetPosition,
		"memory_mode":                  "auto",
		"memory_extract_delay_seconds": 0,
		"memory_vector_recall":         true,
		"memory_instructions":          "Capture shoe size and carrier preference.",
	}, authHdr)
	if putSet.Code != http.StatusOK || !strings.Contains(putSet.Body.String(), `"memory_extract_delay_seconds":0`) {
		t.Fatalf("update memory settings failed: %d %s", putSet.Code, putSet.Body.String())
	}

	// 2. Agent Profile catalog exposes search_visitor_memory and memory_enabled toggle.
	profList := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/agent-profiles", nil, authHdr)
	if profList.Code != http.StatusOK || !strings.Contains(profList.Body.String(), `"search_visitor_memory"`) {
		t.Fatalf("expected search_visitor_memory in tool catalog, got %d %s", profList.Code, profList.Body.String())
	}

	// 3. Create visitor + conversation and exercise Desk Memory 2.0 governance endpoints.
	visRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/token", map[string]any{
		"external_id":  "buyer-mem2-" + uuid.NewString()[:8],
		"display_name": "Memory 2.0 Visitor",
	}, nil)
	var visTok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(visRec.Body.Bytes(), &visTok)
	visHdr := map[string]string{"Authorization": "Bearer " + visTok.Token}

	convRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations", map[string]any{"title": "Memory V2"}, visHdr)
	var convResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(convRec.Body.Bytes(), &convResp)

	// Send visitor chat turn -> triggers debounced extraction job (delay=0).
	msgRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", map[string]any{
		"content": "我平时运动鞋穿42码，最近周末经常在家收货",
	}, visHdr)
	if msgRec.Code != http.StatusOK {
		t.Fatalf("visitor message failed: %d %s", msgRec.Code, msgRec.Body.String())
	}

	// Wait for the async OnVisitorMessage goroutine to enqueue, drain due jobs, and verify extracted memories appear.
	var bundle struct {
		Memories []struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		} `json:"memories"`
		Pending []struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		} `json:"pending"`
		History              []any `json:"history"`
		VisitorMemoryEnabled bool  `json:"visitor_memory_enabled"`
		Generation           int32 `json:"generation"`
	}
	var lastBundleBody string
	for range 40 {
		_, _ = app.MemoryService.ProcessDueExtractions(context.Background(), 20)
		bundleRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/conversations/"+convResp.ID+"/memories", nil, authHdr)
		if bundleRec.Code != http.StatusOK {
			t.Fatalf("get memories bundle failed: %d %s", bundleRec.Code, bundleRec.Body.String())
		}
		lastBundleBody = bundleRec.Body.String()
		_ = json.Unmarshal(bundleRec.Body.Bytes(), &bundle)
		if len(bundle.Memories) > 0 && len(bundle.Pending) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(bundle.Memories) == 0 || len(bundle.Pending) == 0 {
		t.Fatalf("expected active stated memory + pending inferred memory, got %s", lastBundleBody)
	}

	// Inline edit active memory.
	editRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/memories/"+bundle.Memories[0].ID, map[string]any{
		"category": "profile",
		"content":  "常穿 42.5 码跑鞋",
		"tier":     "stable",
	}, authHdr)
	if editRec.Code != http.StatusOK || !strings.Contains(editRec.Body.String(), "42.5") {
		t.Fatalf("patch memory failed: %d %s", editRec.Code, editRec.Body.String())
	}

	// Reject pending memory -> archives & suppresses it.
	rejRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/memories/"+bundle.Pending[0].ID+"/reject", nil, authHdr)
	if rejRec.Code != http.StatusOK {
		t.Fatalf("reject memory failed: %d %s", rejRec.Code, rejRec.Body.String())
	}

	// Clear visitor memories -> empties active/pending and increments generation.
	clearRec := doJSON(t, app.Handler, http.MethodDelete, "/api/v1/desk/conversations/"+convResp.ID+"/memories", nil, authHdr)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear memories failed: %d %s", clearRec.Code, clearRec.Body.String())
	}
	var clearResp struct {
		Generation int32 `json:"generation"`
	}
	_ = json.Unmarshal(clearRec.Body.Bytes(), &clearResp)
	if clearResp.Generation <= bundle.Generation {
		t.Fatalf("expected clear to bump generation > %d, got %d", bundle.Generation, clearResp.Generation)
	}

	// Toggle visitor memory enabled false.
	togRec := doJSON(t, app.Handler, http.MethodPatch, "/api/v1/desk/conversations/"+convResp.ID+"/memory-state", map[string]any{
		"enabled": false,
	}, authHdr)
	if togRec.Code != http.StatusOK || !strings.Contains(togRec.Body.String(), `"enabled":false`) {
		t.Fatalf("toggle visitor memory state failed: %d %s", togRec.Code, togRec.Body.String())
	}

	// 4. Long-conversation compaction checkpoint persisted to PG and cleared by /clear-context.
	convUUID := uuid.MustParse(convResp.ID)
	convRow, err := app.ConversationService.Get(context.Background(), app.AuthService.DefaultWorkspaceID(), convUUID)
	if err != nil {
		t.Fatalf("Get conv: %v", err)
	}
	for i := range 22 {
		role := "visitor"
		if i%2 == 1 {
			role = "assistant"
		}
		if _, aErr := app.ConversationService.AppendMessage(
			context.Background(),
			uuid.UUID(convRow.WorkspaceID.Bytes),
			convUUID,
			role,
			"test",
			fmt.Sprintf("history turn %d on order ORD-8801", i),
			nil,
		); aErr != nil {
			t.Fatalf("append history msg %d: %v", i, aErr)
		}
	}

	msgLong := doJSON(t, app.Handler, http.MethodPost, "/api/v1/visitor/conversations/"+convResp.ID+"/messages", map[string]any{
		"content": "请问换货进度如何？",
	}, visHdr)
	if msgLong.Code != http.StatusOK {
		t.Fatalf("long conversation message failed: %d %s", msgLong.Code, msgLong.Body.String())
	}
	mu.Lock()
	gotCompactor := compactorCalls
	gotExtractor := extractorCalls
	mu.Unlock()
	if gotCompactor == 0 || gotExtractor == 0 {
		t.Fatalf("expected both compactor (%d) and extractor (%d) calls > 0", gotCompactor, gotExtractor)
	}

	cpRow, err := app.Queries.GetCompactionCheckpoint(context.Background(), sqlc.GetCompactionCheckpointParams{
		ConversationID: pgtype.UUID{Bytes: convUUID, Valid: true},
		WorkspaceID:    convRow.WorkspaceID,
	})
	if err != nil || !strings.Contains(cpRow.Summary, "ORD-8801") {
		t.Fatalf("expected persisted PG compaction checkpoint, got %+v (err=%v)", cpRow, err)
	}

	// Clearing context removes compaction checkpoint cleanly.
	clrCtx := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/conversations/"+convResp.ID+"/clear-context", nil, authHdr)
	if clrCtx.Code != http.StatusOK {
		t.Fatalf("clear-context failed: %d %s", clrCtx.Code, clrCtx.Body.String())
	}
	if _, cpErr := app.Queries.GetCompactionCheckpoint(context.Background(), sqlc.GetCompactionCheckpointParams{
		ConversationID: pgtype.UUID{Bytes: convUUID, Valid: true},
		WorkspaceID:    convRow.WorkspaceID,
	}); cpErr == nil {
		t.Fatalf("expected compaction checkpoint deleted on context clear")
	}
}
