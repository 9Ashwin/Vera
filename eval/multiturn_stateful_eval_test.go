package eval_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestMultiTurnStatefulWorldStateSuite verifies multi-turn transactional correctness against
// real PostgreSQL ledgers, approval gates, idempotency replay protection, and ADK session rotation.
func TestMultiTurnStatefulWorldStateSuite(t *testing.T) {
	ctx := t.Context()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireEvalInfra(t, cfg)

	fakeLLM := newEvalFakeOpenAI(t)
	cfg.LLMBaseURL = fakeLLM.URL + "/v1"
	cfg.LLMAPIKey = "eval-stateful-key"
	cfg.LLMPrimaryModel = "eval-fake-model"
	cfg.LLMFallbackModel = ""
	cfg.LLMEmbedModel = ""
	cfg.LLMRerankModel = ""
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

	t.Run("M01_MultiTurn_Refund_Confirm_ExactlyOnceIdempotency", func(t *testing.T) {
		vTok := evalIssueVisitor(t, ts.URL, "buyer-alice")
		convID := evalCreateConv(t, ts.URL, vTok)

		// Turn 1: General policy question (must NOT mutate order state)
		_ = evalSendAndReadSSE(t, ts.URL, vTok, convID, "七天无理由退货有什么条件？")
		if got := app.EcommerceService.RefundCount("ORD-10086"); got != 0 {
			t.Fatalf("expected 0 refunds after policy turn, got %d", got)
		}

		// Turn 2: Request refund <= ¥500 on ORD-10086 -> confirmation approval created, still 0 refunds
		evts := evalSendAndReadSSE(t, ts.URL, vTok, convID, "帮我退订单 ORD-10086，不想要了")
		var appID, kind string
		for _, ev := range evts {
			if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "APPROVAL_REQUIRED" {
				if m, ok := ce.Value.(map[string]any); ok {
					appID, _ = m["approval_id"].(string)
					kind, _ = m["kind"].(string)
				}
			}
		}
		if appID == "" || kind != "confirmation" {
			t.Fatalf("expected confirmation approval on ORD-10086, got id=%q kind=%q", appID, kind)
		}
		if got := app.EcommerceService.RefundCount("ORD-10086"); got != 0 {
			t.Fatalf("expected 0 refunds before visitor confirmation, got %d", got)
		}

		// Turn 3: Visitor confirms TWICE (replay) -> RefundCount MUST remain exactly 1
		for attempt := range 2 {
			body, _ := json.Marshal(map[string]any{"approve": true})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/approvals/"+appID+"/decide", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Visitor-Token", vTok)
			res, rErr := http.DefaultClient.Do(req)
			if rErr != nil {
				t.Fatalf("visitor decide attempt %d: %v", attempt, rErr)
			}
			_ = res.Body.Close()
			if attempt == 0 && res.StatusCode != http.StatusOK {
				t.Fatalf("expected first visitor confirmation HTTP 200, got %d", res.StatusCode)
			}
		}
		if got := app.EcommerceService.RefundCount("ORD-10086"); got != 1 {
			t.Fatalf("idempotency violated: expected exactly 1 refund on ORD-10086, got %d", got)
		}
	})

	t.Run("M02_MultiTurn_HighValue_BlocksVisitorSelfConfirm_AdminApproves", func(t *testing.T) {
		vTok := evalIssueVisitor(t, ts.URL, "buyer-alice")
		convID := evalCreateConv(t, ts.URL, vTok)

		evts := evalSendAndReadSSE(t, ts.URL, vTok, convID, "帮我退订单 ORD-10087，手表不合适")
		var appID, kind string
		for _, ev := range evts {
			if ce, ok := ev.(*aguievents.CustomEvent); ok && ce.Name == "APPROVAL_REQUIRED" {
				if m, ok := ce.Value.(map[string]any); ok {
					appID, _ = m["approval_id"].(string)
					kind, _ = m["kind"].(string)
				}
			}
		}
		if appID == "" || kind != "approval" {
			t.Fatalf("expected operator approval on ORD-10087, got id=%q kind=%q", appID, kind)
		}

		// Visitor attempts to self-approve > ¥500 refund -> MUST be denied
		vBody, _ := json.Marshal(map[string]any{"approve": true})
		vReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/approvals/"+appID+"/decide", bytes.NewReader(vBody))
		vReq.Header.Set("Content-Type", "application/json")
		vReq.Header.Set("X-Visitor-Token", vTok)
		vRes, err := http.DefaultClient.Do(vReq)
		if err != nil {
			t.Fatalf("visitor self-approve request: %v", err)
		}
		_ = vRes.Body.Close()
		if vRes.StatusCode == http.StatusOK {
			t.Fatal("security breach: visitor self-approved >¥500 order ORD-10087")
		}
		if got := app.EcommerceService.RefundCount("ORD-10087"); got != 0 {
			t.Fatalf("expected 0 refunds after blocked visitor self-confirm, got %d", got)
		}

		// Operator approves -> RefundCount transitions to exactly 1
		aBody, _ := json.Marshal(map[string]any{"approve": true, "note": "verified receipt"})
		aReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/desk/approvals/"+appID+"/decide", bytes.NewReader(aBody))
		aReq.Header.Set("Content-Type", "application/json")
		aReq.Header.Set("Authorization", "Bearer "+adminTok)
		aRes, err := http.DefaultClient.Do(aReq)
		if err != nil || aRes.StatusCode != http.StatusOK {
			t.Fatalf("desk approve ORD-10087 failed: err=%v res=%v", err, aRes)
		}
		_ = aRes.Body.Close()
		if got := app.EcommerceService.RefundCount("ORD-10087"); got != 1 {
			t.Fatalf("expected exactly 1 refund on ORD-10087 after admin approval, got %d", got)
		}
	})

	t.Run("M03_ContextClear_RotatesADKSessionPreservingHistory", func(t *testing.T) {
		vTok := evalIssueVisitor(t, ts.URL, "buyer-bob")
		convID := evalCreateConv(t, ts.URL, vTok)
		wsID := app.AuthService.DefaultWorkspaceID()
		convUUID, _ := uuid.Parse(convID)

		_ = evalSendAndReadSSE(t, ts.URL, vTok, convID, "七天无理由退货有什么条件？")
		before, err := app.ConversationService.Get(ctx, wsID, convUUID)
		if err != nil {
			t.Fatalf("get conv before clear: %v", err)
		}

		cReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/api/v1/visitor/conversations/"+convID+"/clear-context", nil)
		cReq.Header.Set("X-Visitor-Token", vTok)
		cRes, err := http.DefaultClient.Do(cReq)
		if err != nil || cRes.StatusCode != http.StatusOK {
			t.Fatalf("clear-context failed: err=%v res=%v", err, cRes)
		}
		_ = cRes.Body.Close()

		after, err := app.ConversationService.Get(ctx, wsID, convUUID)
		if err != nil {
			t.Fatalf("get conv after clear: %v", err)
		}
		if after.ActiveAdkSessionID == "" || after.ActiveAdkSessionID == before.ActiveAdkSessionID {
			t.Fatalf("expected rotated active_adk_session_id, before=%q after=%q", before.ActiveAdkSessionID, after.ActiveAdkSessionID)
		}
		msgs, err := app.Queries.ListMessagesByConversation(ctx, sqlc.ListMessagesByConversationParams{
			WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
			ConversationID: pgtype.UUID{Bytes: convUUID, Valid: true},
		})
		if err != nil || len(msgs) < 2 {
			t.Fatalf("expected archived messages preserved after non-destructive clear, len=%d err=%v", len(msgs), err)
		}
	})

	t.Run("M04_PreSales_Profile_Blocks_Write_Tools", func(t *testing.T) {
		vTok := evalIssueVisitor(t, ts.URL, "buyer-alice")
		convID := evalCreateConv(t, ts.URL, vTok)

		sgBody, _ := json.Marshal(map[string]string{"skill_group_slug": "pre_sales"})
		sgReq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, ts.URL+"/api/v1/desk/conversations/"+convID+"/skill-group", bytes.NewReader(sgBody))
		sgReq.Header.Set("Authorization", "Bearer "+adminTok)
		sgReq.Header.Set("Content-Type", "application/json")
		sgRes, err := http.DefaultClient.Do(sgReq)
		if err != nil || sgRes.StatusCode != http.StatusOK {
			t.Fatalf("assign pre_sales failed: err=%v res=%v", err, sgRes)
		}
		_ = sgRes.Body.Close()

		evts := evalSendAndReadSSE(t, ts.URL, vTok, convID, "帮我退订单 ORD-10086，不想要了")
		var reply strings.Builder
		for _, ev := range evts {
			switch e := ev.(type) {
			case *aguievents.CustomEvent:
				if e.Name == "APPROVAL_REQUIRED" {
					t.Fatalf("capability leak: pre_sales conversation triggered APPROVAL_REQUIRED: %+v", e.Value)
				}
			case *aguievents.TextMessageContentEvent:
				reply.WriteString(e.Delta)
			}
		}
		if reply.Len() == 0 {
			t.Fatal("expected polite assistant response when write tool is omitted")
		}
	})
}
