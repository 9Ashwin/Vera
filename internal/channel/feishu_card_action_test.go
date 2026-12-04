package channel

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

func TestIMManagerFeishuCardActionAdapter(t *testing.T) {
	mgr := &IMManager{}
	chID := uuid.New()
	wsID := uuid.New()
	ch := sqlc.Channel{
		ID:          pgtype.UUID{Bytes: chID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
		Kind:        TypeFeishu,
	}
	cfg := ChannelConfig{
		AppID:     "cli_test",
		AppSecret: "sec_test",
		Extra: map[string]any{
			"approval_notify_open_ids": "ou_123",
		},
	}

	var got FeishuCardActionEvent
	mgr.SetCardActionHandler(func(_ context.Context, ev FeishuCardActionEvent) (*FeishuCardActionResponse, error) {
		got = ev
		return &FeishuCardActionResponse{
			ToastType:    "success",
			ToastContent: "已批准并执行",
			UpdatedCard:  map[string]any{"header": map[string]any{"template": "green"}},
		}, nil
	})

	adapterFn := mgr.makeFeishuCardActionAdapter(ch, cfg)
	uid := "uid_abc"
	sdkEv := &callback.CardActionTriggerEvent{
		EventV2Base: &larkevent.EventV2Base{
			Header: &larkevent.EventHeader{EventID: "evt_999"},
		},
		Event: &callback.CardActionTriggerRequest{
			Operator: &callback.Operator{
				OpenID: "ou_123",
				UserID: &uid,
			},
			Context: &callback.Context{
				OpenMessageID: "om_msg_1",
				OpenChatID:    "oc_chat_1",
			},
			Action: &callback.CallBackAction{
				Value:     map[string]any{"vera_action": "approval_decide", "decision": "approve"},
				FormValue: map[string]any{"note": "ok"},
			},
		},
	}

	resp, err := adapterFn(t.Context(), sdkEv)
	if err != nil {
		t.Fatalf("adapterFn error: %v", err)
	}
	if got.ChannelID != chID || got.WorkspaceID != wsID || got.OperatorOpenID != "ou_123" || got.OperatorUserID != "uid_abc" || got.OpenMessageID != "om_msg_1" || got.OpenChatID != "oc_chat_1" || got.EventID != "evt_999" {
		t.Fatalf("unexpected mapped event: %+v", got)
	}
	if resp.Toast == nil || resp.Toast.Type != "success" || resp.Toast.Content != "已批准并执行" {
		t.Fatalf("unexpected Toast response: %+v", resp.Toast)
	}
	if resp.Card == nil || resp.Card.Type != "raw" || resp.Card.Data == nil {
		t.Fatalf("unexpected Card response: %+v", resp.Card)
	}

	// Handler error maps cleanly to error Toast instead of WS 500 error.
	mgr.SetCardActionHandler(func(context.Context, FeishuCardActionEvent) (*FeishuCardActionResponse, error) {
		return nil, errors.New("boom")
	})
	errResp, err := adapterFn(t.Context(), sdkEv)
	if err != nil || errResp.Toast == nil || errResp.Toast.Type != "error" {
		t.Fatalf("expected clean error toast on handler failure, got resp=%+v err=%v", errResp, err)
	}
}

func TestFeishuLongConnClientStartExitsPromptlyOnCancelAndClose(t *testing.T) {
	unblock := make(chan struct{})
	defer close(unblock)

	started := make(chan struct{}, 1)
	cli := &FeishuLongConnClient{
		startClient: func(context.Context) error {
			started <- struct{}{}
			<-unblock
			return nil
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- cli.Start(ctx)
	}()

	<-started
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled on cancel, got %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Start deadlocked after context cancel even though runner stayed blocked")
	}

	cli2 := &FeishuLongConnClient{
		startClient: func(context.Context) error {
			<-unblock
			return nil
		},
	}
	cli2.Close()
	if err := cli2.Start(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected immediate context.Canceled when Start called after Close, got %v", err)
	}
	if !cli2.isClosed() {
		t.Fatal("expected isClosed() to be true after Close()")
	}
}
