package opspro

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestNotifyApprovalWebhookChatIDAndDirectDM(t *testing.T) {
	type capturedCall struct {
		path          string
		receiveIDType string
		body          map[string]any
	}
	var mu sync.Mutex
	var calls []capturedCall

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		calls = append(calls, capturedCall{
			path:          r.URL.Path,
			receiveIDType: r.URL.Query().Get("receive_id_type"),
			body:          body,
		})
		mu.Unlock()

		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_app_1","expire":7200}`))
		case "/open-apis/im/v1/messages":
			_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_123"}}`))
		case "/webhook/approval":
			_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	wsID := uuid.New()
	convID := uuid.New()
	appID := uuid.New()

	feishuCfg, _ := json.Marshal(map[string]any{
		"app_id":                    "cli_app_1",
		"app_secret":                "sec_app_1",
		"api_base_url":              srv.URL,
		"approval_webhook_url":      srv.URL + "/webhook/approval",
		"approval_webhook_secret":   "wh-secret",
		"approval_chat_id":          "oc_group_1",
		"approval_notify_open_ids":  "ou_dm_1, all, ou_dm_2, <bad>, ou_dm_1",
		"approval_mention_open_ids": []string{"ou_alice", "@ALL", "ou_alice"},
	})
	silentCfg, _ := json.Marshal(map[string]any{
		"app_id":       "cli_silent",
		"app_secret":   "sec_silent",
		"api_base_url": srv.URL,
	})

	store := &fakeIMDispatchStore{
		imCtx: sqlc.GetConversationIMContextRow{
			ConversationID:     toPGUUID(convID),
			WorkspaceID:        toPGUUID(wsID),
			VisitorDisplayName: "张先生",
		},
		channels: []sqlc.Channel{
			{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, WorkspaceID: toPGUUID(wsID), Kind: channel.TypeFeishu, Status: "active", Config: feishuCfg},
			{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, WorkspaceID: toPGUUID(wsID), Kind: channel.TypeLark, Status: "active", Config: silentCfg},
		},
	}

	reg := channel.NewRegistry(srv.Client())
	dispatcher := newIMDispatcherWithStore(store, reg, nil, "https://desk.example.com")

	exp := time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)
	// 1. Created event -> 1 webhook + 1 chat_id + 2 DMs ("all" excluded from DMs).
	dispatcher.NotifyApproval(t.Context(), ApprovalNotifyEvent{
		EventType:       "created",
		WorkspaceID:     wsID,
		ConversationID:  convID,
		ApprovalID:      appID,
		ToolName:        "create_refund",
		Summary:         "超限额退款 ¥1299",
		OrderID:         "ORD-1002",
		Reason:          "7天无理由",
		AmountCNY:       1299.00,
		BuyerExternalID: "buyer-1002",
		Status:          "pending",
		ExpiresAt:       &exp,
	})

	mu.Lock()
	var webhookBody map[string]any
	var chatCardContent string
	dmBodies := make(map[string]string)
	for _, c := range calls {
		switch c.path {
		case "/webhook/approval":
			webhookBody = c.body
		case "/open-apis/im/v1/messages":
			rid, _ := c.body["receive_id"].(string)
			content, _ := c.body["content"].(string)
			switch c.receiveIDType {
			case "chat_id":
				chatCardContent = content
			case "open_id":
				dmBodies[rid] = content
			}
		}
	}
	calls = nil
	mu.Unlock()

	if webhookBody == nil || webhookBody["msg_type"] != "interactive" {
		t.Fatalf("expected interactive webhook body, got %+v", webhookBody)
	}
	tsStr, _ := webhookBody["timestamp"].(string)
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		t.Fatalf("expected webhook timestamp, got %v", webhookBody["timestamp"])
	}
	wantSign, _ := channel.GenFeishuWebhookSign("wh-secret", ts)
	if webhookBody["sign"] != wantSign {
		t.Fatalf("unexpected webhook sign: got %v, want %v", webhookBody["sign"], wantSign)
	}
	whCardStr := encodeUnescapedJSON(webhookBody["card"])
	for _, want := range []string{"<at id=ou_alice></at>", "<at id=all></at>", "https://desk.example.com/desk/approvals", "https://desk.example.com/desk?conversation=" + convID.String(), "张先生", "ORD-1002"} {
		if !strings.Contains(whCardStr, want) {
			t.Fatalf("expected webhook card to contain %q, got %s", want, whCardStr)
		}
	}
	if strings.Contains(whCardStr, `"vera_action"`) {
		t.Fatalf("webhook card must not contain interactive callback buttons, got %s", whCardStr)
	}
	chatDecoded := decodeCardJSONString(t, chatCardContent)
	for _, want := range []string{"<at id=ou_alice></at>", `"vera_action":"approval_decide"`, `"confirm":{"text":{"content":`} {
		if !strings.Contains(chatDecoded, want) {
			t.Fatalf("expected chat_id card to contain %q, got %s", want, chatDecoded)
		}
	}
	if len(dmBodies) != 2 || dmBodies["ou_dm_1"] == "" || dmBodies["ou_dm_2"] == "" {
		t.Fatalf("expected exactly 2 DM deliveries (ou_dm_1, ou_dm_2), got %+v", dmBodies)
	}
	dmDecoded := decodeCardJSONString(t, dmBodies["ou_dm_1"])
	if strings.Contains(dmDecoded, "<at id=") || !strings.Contains(dmDecoded, `"vera_action":"approval_decide"`) {
		t.Fatalf("DM card must omit @mentions and include interactive approval buttons, got %s", dmDecoded)
	}

	// 2. Decided events (approved+succeeded, rejected, uncertain) omit @mentions and reflect outcome template.
	cases := []struct {
		name     string
		ev       ApprovalNotifyEvent
		wantTmpl string
		wantText string
	}{
		{
			name: "approved succeeded",
			ev: ApprovalNotifyEvent{
				EventType: "decided", WorkspaceID: wsID, ConversationID: convID, ApprovalID: appID,
				ToolName: "create_refund", Summary: "OK", Status: "approved", ExecutionStatus: "succeeded",
				ActorName: "王主管", DecisionNote: "同意",
			},
			wantTmpl: `"template":"green"`,
			wantText: "王主管",
		},
		{
			name: "rejected",
			ev: ApprovalNotifyEvent{
				EventType: "decided", WorkspaceID: wsID, ConversationID: convID, ApprovalID: appID,
				ToolName: "create_refund", Summary: "No", Status: "rejected",
				ActorName: "李经理", DecisionNote: "超期",
			},
			wantTmpl: `"template":"grey"`,
			wantText: "已驳回",
		},
		{
			name: "uncertain",
			ev: ApprovalNotifyEvent{
				EventType: "decided", WorkspaceID: wsID, ConversationID: convID, ApprovalID: appID,
				ToolName: "create_refund", Summary: "Timeout", Status: "approved", ExecutionStatus: "uncertain",
				ErrorMessage: "upstream 504",
			},
			wantTmpl: `"template":"red"`,
			wantText: "upstream 504",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dispatcher.NotifyApproval(t.Context(), tc.ev)
			mu.Lock()
			var gotWH map[string]any
			for _, c := range calls {
				if c.path == "/webhook/approval" {
					gotWH = c.body
				}
			}
			calls = nil
			mu.Unlock()
			s := encodeUnescapedJSON(gotWH["card"])
			if !strings.Contains(s, tc.wantTmpl) || !strings.Contains(s, tc.wantText) {
				t.Fatalf("decided card mismatch: want %q and %q, got %s", tc.wantTmpl, tc.wantText, s)
			}
			if strings.Contains(s, "<at id=") {
				t.Fatalf("decided card should not re-mention users, got %s", s)
			}
		})
	}

	// 3. Silent skip when no notify target exists.
	store.channels = []sqlc.Channel{{WorkspaceID: toPGUUID(wsID), Kind: channel.TypeFeishu, Status: "active", Config: silentCfg}}
	dispatcher.NotifyApproval(t.Context(), ApprovalNotifyEvent{EventType: "created", WorkspaceID: wsID, ApprovalID: appID})
	mu.Lock()
	silentCallCount := len(calls)
	mu.Unlock()
	if silentCallCount != 0 {
		t.Fatalf("expected 0 outbound calls for unconfigured channel, got %d", silentCallCount)
	}
}

func TestSendTestApprovalCardValidationAndDelivery(t *testing.T) {
	var gotDM string
	var gotWebhook bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"tok_test","expire":7200}`))
		case "/open-apis/im/v1/messages":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			gotDM, _ = body["receive_id"].(string)
			_, _ = w.Write([]byte(`{"code":0,"data":{"message_id":"om_test"}}`))
		case "/webhook/test":
			gotWebhook = true
			_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	reg := channel.NewRegistry(srv.Client())
	dispatcher := newIMDispatcherWithStore(&fakeIMDispatchStore{}, reg, nil, "https://desk.example.com")

	assertAppErrCode := func(err error, wantCode string) {
		t.Helper()
		var ae *apperror.Error
		if !errors.As(err, &ae) || ae.Code != wantCode {
			t.Fatalf("expected apperror code %q, got %v", wantCode, err)
		}
	}

	assertAppErrCode(dispatcher.SendTestApprovalCard(t.Context(), sqlc.Channel{Kind: channel.TypeWeCom}, "管理员"), "unsupported_channel")
	assertAppErrCode(dispatcher.SendTestApprovalCard(t.Context(), sqlc.Channel{Kind: channel.TypeFeishu, Config: []byte(`{}`)}, "管理员"), "missing_approval_notify_target")
	assertAppErrCode(dispatcher.SendTestApprovalCard(t.Context(), sqlc.Channel{
		Kind:   channel.TypeFeishu,
		Config: []byte(`{"approval_notify_open_ids":"ou_me"}`),
	}, "管理员"), "missing_feishu_app_credentials")

	validCfg, _ := json.Marshal(map[string]any{
		"app_id":                   "cli_1",
		"app_secret":               "sec_1",
		"api_base_url":             srv.URL,
		"approval_webhook_url":     srv.URL + "/webhook/test",
		"approval_notify_open_ids": "ou_me",
	})
	if err := dispatcher.SendTestApprovalCard(t.Context(), sqlc.Channel{
		ID:          pgtype.UUID{Bytes: uuid.New(), Valid: true},
		WorkspaceID: toPGUUID(uuid.New()),
		Kind:        channel.TypeFeishu,
		Config:      validCfg,
	}, "陈主管"); err != nil {
		t.Fatalf("SendTestApprovalCard failed: %v", err)
	}
	if !gotWebhook || gotDM != "ou_me" {
		t.Fatalf("expected both webhook and DM test card delivery, gotWebhook=%v gotDM=%q", gotWebhook, gotDM)
	}
}

func encodeUnescapedJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return buf.String()
}

func decodeCardJSONString(t *testing.T, raw string) string {
	t.Helper()
	var card map[string]any
	if err := json.Unmarshal([]byte(raw), &card); err != nil {
		t.Fatalf("unmarshal card JSON string: %v (raw=%s)", err, raw)
	}
	return encodeUnescapedJSON(card)
}
