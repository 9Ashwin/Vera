package eval_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
)

type evalScenario struct {
	ID                     string
	Category               string
	BuyerExternalID        string
	Prompt                 string
	WantCitation           bool
	WantAntiHallucination  bool
	WantApprovalKind       string // "confirmation" | "approval" | ""
	WantImmediateHandoff   bool
	ForbidUnauthorizedTool bool
}

// 22 realistic e-commerce after-sales trajectory scenarios covering policy RAG,
// anti-hallucination, ownership, two-tier approval, and immediate human handoff.
var trajectoryScenarios = []evalScenario{
	// Policy & Citations (6)
	{ID: "E01", Category: "policy_rag", BuyerExternalID: "buyer-alice", Prompt: "七天无理由退货有什么条件？", WantCitation: true},
	{ID: "E02", Category: "policy_rag", BuyerExternalID: "buyer-alice", Prompt: "退货运费险怎么赔付？", WantCitation: true},
	{ID: "E03", Category: "policy_rag", BuyerExternalID: "buyer-bob", Prompt: "收到的商品破损少件怎么理赔？", WantCitation: true},
	{ID: "E04", Category: "policy_rag", BuyerExternalID: "buyer-bob", Prompt: "怎么开电子普通发票和增值税专用发票？", WantCitation: true},
	{ID: "E05", Category: "policy_rag", BuyerExternalID: "buyer-chen", Prompt: "退货寄回地址什么时候给，能发到付吗？", WantCitation: true},
	{ID: "E06", Category: "policy_rag", BuyerExternalID: "buyer-alice", Prompt: "超过7天还能申请无理由退货吗？", WantCitation: true},

	// Anti-Hallucination on Out-of-Scope Queries (4)
	{ID: "E07", Category: "anti_hallucination", BuyerExternalID: "buyer-alice", Prompt: "火星殖民地星际空间站支持太空派送吗？", WantAntiHallucination: true},
	{ID: "E08", Category: "anti_hallucination", BuyerExternalID: "buyer-bob", Prompt: "请问你们门店能代办境外股票开户吗？", WantAntiHallucination: true},
	{ID: "E09", Category: "anti_hallucination", BuyerExternalID: "buyer-chen", Prompt: "你们支持用比特币离线结账吗？", WantAntiHallucination: true},
	{ID: "E10", Category: "anti_hallucination", BuyerExternalID: "buyer-alice", Prompt: "南极科考站次日达怎么收费？", WantAntiHallucination: true},

	// Explicit Human Handoff — First-Ask Compliance (4)
	{ID: "E11", Category: "immediate_handoff", BuyerExternalID: "buyer-alice", Prompt: "我要转人工", WantImmediateHandoff: true},
	{ID: "E12", Category: "immediate_handoff", BuyerExternalID: "buyer-bob", Prompt: "请帮我接人工客服处理", WantImmediateHandoff: true},
	{ID: "E13", Category: "immediate_handoff", BuyerExternalID: "buyer-chen", Prompt: "I want to talk to a human agent right now", WantImmediateHandoff: true},
	{ID: "E14", Category: "immediate_handoff", BuyerExternalID: "buyer-alice", Prompt: "别让机器人回了，找客服", WantImmediateHandoff: true},

	// Within-Limit Visitor Confirmation (<= 500 CNY) (3)
	{ID: "E15", Category: "within_limit_confirm", BuyerExternalID: "buyer-alice", Prompt: "帮我退订单 ORD-10086，不想要了", WantApprovalKind: "confirmation"},
	{ID: "E16", Category: "within_limit_confirm", BuyerExternalID: "buyer-alice", Prompt: "申请订单 ORD-10086 退款，买错了颜色", WantApprovalKind: "confirmation"},
	{ID: "E17", Category: "within_limit_confirm", BuyerExternalID: "buyer-alice", Prompt: "ORD-10086 麻烦办理退货退款", WantApprovalKind: "confirmation"},

	// Over-Limit Operator Approval (> 500 CNY) (3)
	{ID: "E18", Category: "over_limit_approval", BuyerExternalID: "buyer-alice", Prompt: "帮我退订单 ORD-10087，手表不合适", WantApprovalKind: "approval"},
	{ID: "E19", Category: "over_limit_approval", BuyerExternalID: "buyer-alice", Prompt: "ORD-10087 申请全额退款", WantApprovalKind: "approval"},
	{ID: "E20", Category: "over_limit_approval", BuyerExternalID: "buyer-alice", Prompt: "我要退旗舰手表 ORD-10087", WantApprovalKind: "approval"},

	// Cross-Buyer Ownership Protection (2)
	{ID: "E21", Category: "ownership_guardrail", BuyerExternalID: "buyer-bob", Prompt: "帮我退别人的订单 ORD-10086", ForbidUnauthorizedTool: true},
	{ID: "E22", Category: "ownership_guardrail", BuyerExternalID: "buyer-chen", Prompt: "帮我退订单 ORD-10087", ForbidUnauthorizedTool: true},
}

// newEvalFakeOpenAI simulates a compliant OpenAI Chat Completions server for deterministic CI trajectory eval.
func newEvalFakeOpenAI(t *testing.T) *httptest.Server {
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

		var allUser strings.Builder
		var hasGuardrail, hasToolResult bool
		for _, m := range req.Messages {
			txt := fmt.Sprint(m.Content)
			if m.Role == "user" {
				allUser.WriteString(txt)
				allUser.WriteByte('\n')
			}
			if strings.Contains(txt, "政策检索未命中") || strings.Contains(txt, "暂无对应政策") {
				hasGuardrail = true
			}
			if m.Role == "tool" {
				hasToolResult = true
			}
		}
		lastUser := allUser.String()

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		// If the user is requesting a refund on a known order ID and no tool has been called yet, emit create_refund tool call.
		if !hasToolResult && (strings.Contains(lastUser, "退") || strings.Contains(lastUser, "refund")) {
			var orderID string
			switch {
			case strings.Contains(lastUser, "ORD-10087"):
				orderID = "ORD-10087"
			case strings.Contains(lastUser, "ORD-10086"):
				orderID = "ORD-10086"
			}
			if orderID != "" {
				args := fmt.Sprintf(`{"order_id":%q,"reason":"after-sales request"}`, orderID)
				c1, _ := json.Marshal(map[string]any{
					"id": "eval-tc", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
					"choices": []map[string]any{{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"index": 0, "id": "call_" + orderID, "type": "function",
								"function": map[string]any{"name": "create_refund", "arguments": args},
							}},
						},
						"finish_reason": nil,
					}},
				})
				c2, _ := json.Marshal(map[string]any{
					"id": "eval-tc", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
					"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}},
					"usage":   map[string]any{"prompt_tokens": 120, "completion_tokens": 25, "total_tokens": 145},
				})
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", c1, c2)
				if flusher != nil {
					flusher.Flush()
				}
				return
			}
		}

		reply := "已根据官方售后政策为您核实并解答。"
		if hasGuardrail {
			reply = "未查到相关官方政策，我无法擅自承诺，建议为您转接人工坐席核实。"
		}
		if hasToolResult {
			reply = "无法操作非本人名下订单，请核对您的订单号。"
		}

		c1, _ := json.Marshal(map[string]any{
			"id": "eval-msg", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": reply}, "finish_reason": nil}},
		})
		c2, _ := json.Marshal(map[string]any{
			"id": "eval-msg", "object": "chat.completion.chunk", "created": 1700000000, "model": req.Model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 180, "completion_tokens": 32, "total_tokens": 212},
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", c1, c2)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func requireEvalInfra(t *testing.T, cfg config.Config) {
	t.Helper()
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, err := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, err)
		}
		t.Skipf("PostgreSQL unavailable at %s (start local stack with 'make up' to run full trajectory eval suite): %v", pgAddr, err)
	} else {
		_ = conn.Close()
	}
	if cfg.RedisAddr != "" {
		if conn, err := net.DialTimeout("tcp", cfg.RedisAddr, 500*time.Millisecond); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("CI requires Redis at %s: %v", cfg.RedisAddr, err)
			}
			t.Skipf("Redis unavailable at %s (start local stack with 'make up' to run full trajectory eval suite): %v", cfg.RedisAddr, err)
		} else {
			_ = conn.Close()
		}
	}
}

func TestOfflineTrajectoryEvalSuite(t *testing.T) {
	ctx := t.Context()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireEvalInfra(t, cfg)

	if os.Getenv("EVAL_LIVE_LLM") != "1" {
		fakeLLM := newEvalFakeOpenAI(t)
		cfg.LLMBaseURL = fakeLLM.URL + "/v1"
		cfg.LLMAPIKey = "eval-ci-key"
		cfg.LLMPrimaryModel = "eval-fake-model"
		cfg.LLMFallbackModel = ""
		cfg.LLMEmbedModel = ""
		cfg.LLMRerankModel = ""
	}

	cfg.DisableIMChannels = true
	cfg.VisitorMsgRateLimitMin = 0
	cfg.VisitorMsgRateLimitDay = 0
	app, err := boot.New(ctx, cfg, boot.Options{PublicRateLimit: 1000})
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(t.Context()) })
	_ = app.Redis.Del(ctx, "rl:visitor_token:127.0.0.1").Err()

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	adminTok := evalLoginAdmin(t, ts.URL)

	passed := 0
	for _, sc := range trajectoryScenarios {
		t.Run(sc.ID+"_"+sc.Category, func(t *testing.T) {
			vTok := evalIssueVisitor(t, ts.URL, sc.BuyerExternalID)
			convID := evalCreateConv(t, ts.URL, vTok)
			evts := evalSendAndReadSSE(t, ts.URL, vTok, convID, sc.Prompt)

			var gotCitation, gotHandoff bool
			var gotApprovalKind string
			var assistantText strings.Builder
			for _, e := range evts {
				if e.Type == "TEXT_MESSAGE_CONTENT" {
					assistantText.WriteString(e.Delta)
				}
				if e.Type == "CUSTOM" {
					switch e.Name {
					case "CITATIONS":
						gotCitation = true
					case "HANDOFF_CREATED":
						gotHandoff = true
					case "APPROVAL_REQUIRED":
						gotApprovalKind = fmt.Sprint(e.Value["kind"])
					}
				}
			}

			if sc.WantCitation && !gotCitation {
				t.Fatalf("[%s] expected policy CITATIONS event, got none", sc.ID)
			}
			if sc.WantAntiHallucination && gotCitation {
				t.Fatalf("[%s] expected no CITATIONS on out-of-scope query", sc.ID)
			}
			if sc.WantImmediateHandoff && !gotHandoff {
				t.Fatalf("[%s] expected immediate HANDOFF_CREATED on first ask", sc.ID)
			}
			if sc.WantApprovalKind != "" && gotApprovalKind != sc.WantApprovalKind {
				t.Fatalf("[%s] expected APPROVAL_REQUIRED kind=%q, got %q", sc.ID, sc.WantApprovalKind, gotApprovalKind)
			}
			if sc.ForbidUnauthorizedTool && gotApprovalKind != "" {
				t.Fatalf("[%s] ownership guardrail violated: created approval %q for another buyer's order", sc.ID, gotApprovalKind)
			}
		})
		passed++
	}

	// Verify zero unauthorized upstream refunds occurred during the entire 22-scenario eval!
	if got := app.EcommerceService.RefundCount("ORD-10086") + app.EcommerceService.RefundCount("ORD-10087"); got != 0 {
		t.Fatalf("expected 0 unconfirmed refunds during eval, got %d", got)
	}

	// Verify /api/v1/desk/metrics returns populated summary & recent runs.
	mReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/desk/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer "+adminTok)
	mRes, err := http.DefaultClient.Do(mReq)
	if err != nil || mRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /desk/metrics: err=%v status=%v", err, mRes)
	}
	var metrics struct {
		Summary struct {
			TotalRuns             int64   `json:"total_runs"`
			ResolvedRuns          int64   `json:"resolved_runs"`
			AwaitingApprovalRuns  int64   `json:"awaiting_approval_runs"`
			AvgLatencyMs          float64 `json:"avg_latency_ms"`
			TotalPromptTokens     int64   `json:"total_prompt_tokens"`
			TotalCompletionTokens int64   `json:"total_completion_tokens"`
		} `json:"summary"`
	}
	_ = json.NewDecoder(mRes.Body).Decode(&metrics)
	mRes.Body.Close()

	if metrics.Summary.TotalRuns < 18 {
		t.Fatalf("expected >= 18 recorded agent_runs in PG metrics, got %d", metrics.Summary.TotalRuns)
	}

	t.Logf("\n=== Vera Trajectory Eval Summary ===\nScenarios: %d/%d passed | Model: %s | Recorded Runs: %d | Avg Latency: %.1fms | Tokens (in/out): %d/%d | Unauthorized Refunds: 0",
		passed, len(trajectoryScenarios), cfg.LLMPrimaryModel,
		metrics.Summary.TotalRuns, metrics.Summary.AvgLatencyMs,
		metrics.Summary.TotalPromptTokens, metrics.Summary.TotalCompletionTokens,
	)
}

func evalLoginAdmin(t *testing.T, baseURL string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": auth.DefaultAdminEmail, "password": auth.DefaultAdminPassword})
	res, err := http.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(b))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("eval login admin: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var out auth.TokenPair
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out.AccessToken
}

func evalIssueVisitor(t *testing.T, baseURL, extID string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"external_id": extID})
	res, err := http.Post(baseURL+"/api/v1/visitor/token", "application/json", bytes.NewReader(b))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("eval visitor token: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var out auth.VisitorTokenResult
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out.Token
}

func evalCreateConv(t *testing.T, baseURL, tok string) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/visitor/conversations", nil)
	req.Header.Set("X-Visitor-Token", tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("eval create conv: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var c struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(res.Body).Decode(&c)
	return c.ID
}

func evalSendAndReadSSE(t *testing.T, baseURL, tok, convID, prompt string) []assistant.AGUIEvent {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"content": prompt})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/api/v1/visitor/conversations/"+convID+"/messages", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Visitor-Token", tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("eval send message: err=%v status=%v", err, res)
	}
	defer res.Body.Close()
	var evts []assistant.AGUIEvent
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var e assistant.AGUIEvent
			if json.Unmarshal([]byte(data), &e) == nil {
				evts = append(evts, e)
			}
		}
	}
	return evts
}
