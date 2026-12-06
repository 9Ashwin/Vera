package boot_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/ecommerce"
	"github.com/9Ashwin/vera/internal/ledger"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
)

// newToolCallingFakeOpenAI emits a deterministic tool_call for create_refund on the order ID found in the user prompt.
func newToolCallingFakeOpenAI(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		orderID := "ORD-10086"
		for _, m := range req.Messages {
			txt := fmt.Sprint(m.Content)
			if strings.Contains(txt, "ORD-10087") {
				orderID = "ORD-10087"
			} else if strings.Contains(txt, "ORD-10086") {
				orderID = "ORD-10086"
			}
		}

		argsJSON := fmt.Sprintf(`{"order_id":%q,"reason":"不想要了"}`, orderID)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		chunk1 := map[string]any{
			"id":      "chatcmpl-tool-1",
			"object":  "chat.completion.chunk",
			"created": 1700000000,
			"model":   req.Model,
			"choices": []map[string]any{
				{
					"index": 0,
					"delta": map[string]any{
						"role": "assistant",
						"tool_calls": []map[string]any{
							{
								"index": 0,
								"id":    "call_" + orderID,
								"type":  "function",
								"function": map[string]any{
									"name":      "create_refund",
									"arguments": argsJSON,
								},
							},
						},
					},
					"finish_reason": nil,
				},
			},
		}
		chunk2 := map[string]any{
			"id":      "chatcmpl-tool-1",
			"object":  "chat.completion.chunk",
			"created": 1700000000,
			"model":   req.Model,
			"choices": []map[string]any{
				{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"},
			},
		}
		b1, _ := json.Marshal(chunk1)
		b2, _ := json.Marshal(chunk2)
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", b1, b2)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTwoTierApprovalIdempotencyLedgerAndUncertainNoRetry(t *testing.T) {
	ctx := t.Context()
	fakeLLM := newToolCallingFakeOpenAI(t)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = "test-key"
	cfg.LLMPrimaryModel = "tool-model"
	cfg.LLMFallbackModel = ""

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	// Verify ownership guardrail directly on ecommerce service: buyer-bob cannot query buyer-alice's ORD-10086.
	if _, err := app.EcommerceService.QueryOrder(ctx, "buyer-bob", "ORD-10086"); err == nil {
		t.Fatal("expected ownership error when buyer-bob queries ORD-10086")
	}

	// Authenticate buyer-alice and admin Operator.
	aliceTok := issueVisitorToken(t, ts.URL, "buyer-alice")
	adminTok := loginOperator(t, ts.URL, auth.DefaultAdminEmail, auth.DefaultAdminPassword)

	// --- Scenario 1: Within-limit refund (ORD-10086, ¥199 <= ¥500) -> Visitor Confirmation + Idempotency ---
	conv1 := createVisitorConv(t, ts.URL, aliceTok.Token)
	events1 := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv1, "帮我退订单 ORD-10086")

	var confirmID string
	for _, ev := range events1 {
		if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "APPROVAL_REQUIRED" {
			valMap, _ := ce.Value.(map[string]any)
			if valMap["kind"] != "confirmation" {
				t.Fatalf("expected kind=confirmation for ¥199 order, got %v", valMap["kind"])
			}
			confirmID = fmt.Sprint(valMap["approval_id"])
		}
	}
	if confirmID == "" {
		t.Fatalf("expected APPROVAL_REQUIRED event, got events: %+v", events1)
	}

	// Visitor confirms once -> refund executes upstream once.
	dec1 := decideVisitorApproval(t, ts.URL, aliceTok.Token, confirmID, true)
	if dec1.Approval.Status != "approved" || dec1.ErrorMessage != "" {
		t.Fatalf("visitor confirmation failed: %+v", dec1)
	}
	if got := app.EcommerceService.RefundCount("ORD-10086"); got != 1 {
		t.Fatalf("expected RefundCount(ORD-10086) = 1, got %d", got)
	}

	// Duplicate visitor confirmation click -> idempotent, must NOT execute refund a second time.
	decDup := decideVisitorApproval(t, ts.URL, aliceTok.Token, confirmID, true)
	if decDup.Approval.Status != "approved" {
		t.Fatalf("duplicate confirmation unexpected status: %+v", decDup)
	}
	if got := app.EcommerceService.RefundCount("ORD-10086"); got != 1 {
		t.Fatalf("duplicate confirmation must not double-refund; got RefundCount=%d", got)
	}

	// --- Scenario 2: Over-limit refund (ORD-10087, ¥1299 > ¥500) -> Operator Approval + Uncertain Timeout Protection ---
	conv2 := createVisitorConv(t, ts.URL, aliceTok.Token)
	events2 := sendMessageAndReadSSE(t, ts.URL, aliceTok.Token, conv2, "帮我退订单 ORD-10087")

	var approvalID string
	for _, ev := range events2 {
		if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "APPROVAL_REQUIRED" {
			valMap, _ := ce.Value.(map[string]any)
			if valMap["kind"] != "approval" {
				t.Fatalf("expected kind=approval for ¥1299 order, got %v", valMap["kind"])
			}
			approvalID = fmt.Sprint(valMap["approval_id"])
		}
	}
	if approvalID == "" {
		t.Fatalf("expected APPROVAL_REQUIRED event for ORD-10087, got %+v", events2)
	}

	// Visitor MUST be forbidden (403) from self-confirming an Operator Approval.
	forbidBody, _ := json.Marshal(map[string]any{"approve": true})
	forbidReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/approvals/"+approvalID+"/decide", bytes.NewReader(forbidBody))
	forbidReq.Header.Set("X-Visitor-Token", aliceTok.Token)
	forbidResp, err := http.DefaultClient.Do(forbidReq)
	if err != nil || forbidResp.StatusCode != http.StatusForbidden {
		t.Fatalf("visitor self-approving >500 refund: want 403, got err=%v status=%v", err, forbidResp)
	}
	forbidResp.Body.Close()

	// Inject timeout-after-commit on upstream to verify uncertain ledger state & zero auto-retry!
	app.EcommerceService.SetFailureMode(ecommerce.FailureTimeoutAfterCommit)
	defer app.EcommerceService.SetFailureMode(ecommerce.FailureNone)

	opDec := decideOperatorApproval(t, ts.URL, adminTok.AccessToken, approvalID, true)
	if !opDec.Uncertain {
		t.Fatalf("expected Uncertain=true on timeout_after_commit, got %+v", opDec)
	}
	if got := app.EcommerceService.RefundCount("ORD-10087"); got != 1 {
		t.Fatalf("expected exactly 1 upstream attempt (no auto-retry on uncertain), got %d", got)
	}

	// Calling ledger ExecuteIdempotent again with the same idempotency key must refuse retry.
	key := ledger.BuildIdempotencyKey(mustParseUUID(t, conv2), "create_refund", "ORD-10087")
	_, retryErr := app.LedgerService.ExecuteIdempotent(ctx, ledger.WriteRequest{
		WorkspaceID:    app.AuthService.DefaultWorkspaceID(),
		ConversationID: mustParseUUID(t, conv2),
		ToolCallID:     "call_retry",
		IdempotencyKey: key,
		ToolName:       "create_refund",
	}, func(ctx context.Context) (any, error) {
		t.Fatal("fn must NEVER be invoked when ledger status is uncertain")
		return nil, nil
	})
	if retryErr == nil {
		t.Fatal("expected ErrUncertainExecution on retry of uncertain ledger entry")
	}
}

func issueVisitorToken(t *testing.T, baseURL, externalID string) auth.VisitorTokenResult {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"external_id": externalID})
	res, err := http.Post(baseURL+"/api/v1/visitor/token", "application/json", bytes.NewReader(body))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("issueVisitorToken(%s): err=%v status=%v", externalID, err, res)
	}
	defer res.Body.Close()
	var out auth.VisitorTokenResult
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out
}

func loginOperator(t *testing.T, baseURL, email, password string) auth.TokenPair {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	res, err := http.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("loginOperator(%s): err=%v status=%v", email, err, res)
	}
	defer res.Body.Close()
	var out auth.TokenPair
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out
}

func createVisitorConv(t *testing.T, baseURL, visitorToken string) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/visitor/conversations", nil)
	req.Header.Set("X-Visitor-Token", visitorToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("createVisitorConv: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var conv struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(res.Body).Decode(&conv)
	return conv.ID
}

func decideVisitorApproval(t *testing.T, baseURL, visitorToken, approvalID string, approve bool) ledger.DecisionOutcome {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"approve": approve})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/visitor/approvals/"+approvalID+"/decide", bytes.NewReader(body))
	req.Header.Set("X-Visitor-Token", visitorToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("decideVisitorApproval: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var out ledger.DecisionOutcome
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out
}

func decideOperatorApproval(t *testing.T, baseURL, accessToken, approvalID string, approve bool) ledger.DecisionOutcome {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"approve": approve, "note": "reviewed"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/desk/approvals/"+approvalID+"/decide", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("decideOperatorApproval: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var out ledger.DecisionOutcome
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out
}

func mustParseUUID(t *testing.T, raw string) [16]byte {
	t.Helper()
	var id [16]byte
	parsed, err := parseUUIDString(raw)
	if err != nil {
		t.Fatalf("parse uuid %q: %v", raw, err)
	}
	copy(id[:], parsed[:])
	return id
}

func parseUUIDString(s string) ([16]byte, error) {
	var out [16]byte
	hexStr := strings.ReplaceAll(s, "-", "")
	if len(hexStr) != 32 {
		return out, fmt.Errorf("invalid uuid length: %s", s)
	}
	for i := range 16 {
		var b byte
		_, err := fmt.Sscanf(hexStr[i*2:i*2+2], "%02x", &b)
		if err != nil {
			return out, err
		}
		out[i] = b
	}
	return out, nil
}
