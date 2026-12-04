package channel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type memKFSyncStore struct {
	mu     sync.Mutex
	cursor string
	dedup  map[string]bool
}

func newMemKFSyncStore() *memKFSyncStore {
	return &memKFSyncStore{dedup: make(map[string]bool)}
}

func (s *memKFSyncStore) GetChannelSyncCursor(_ context.Context, _ pgtype.UUID) (sqlc.ChannelSyncCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor == "" {
		return sqlc.ChannelSyncCursor{}, pgx.ErrNoRows
	}
	return sqlc.ChannelSyncCursor{CursorValue: s.cursor}, nil
}

func (s *memKFSyncStore) InsertChannelInboundDedup(_ context.Context, arg sqlc.InsertChannelInboundDedupParams) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dedup[arg.ExternalEventID] {
		return 0, nil
	}
	s.dedup[arg.ExternalEventID] = true
	return 1, nil
}

func (s *memKFSyncStore) UpsertChannelSyncCursor(_ context.Context, arg sqlc.UpsertChannelSyncCursorParams) (sqlc.ChannelSyncCursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursor = arg.CursorValue
	return sqlc.ChannelSyncCursor{CursorValue: arg.CursorValue}, nil
}

type fakeIMTurnHandler struct {
	mu   sync.Mutex
	reqs []IMTurnRequest
}

func (f *fakeIMTurnHandler) ResolveOrCreateConversation(
	_ context.Context, _, _ uuid.UUID, _, _, _, _, _, _ string,
) (uuid.UUID, uuid.UUID, bool, error) {
	return uuid.New(), uuid.New(), false, nil
}

func (f *fakeIMTurnHandler) ClearSession(_ context.Context, _, _ uuid.UUID, _, _, _ string) error {
	return nil
}

func (f *fakeIMTurnHandler) StopActiveRun(_ context.Context, _ uuid.UUID) bool { return false }

func (f *fakeIMTurnHandler) EscalateToHuman(_ context.Context, _, _ uuid.UUID, _, _ string) error {
	return nil
}

func (f *fakeIMTurnHandler) RunStream(_ context.Context, req IMTurnRequest, _ func(string)) (IMTurnResult, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	return IMTurnResult{Reply: "已核实，您的订单已发货！"}, nil
}

type staticKFSyncClient struct {
	page KFSyncPage
}

func (s *staticKFSyncClient) SyncMessages(_ context.Context, _ ChannelConfig, _, _, _ string) (KFSyncPage, error) {
	return s.page, nil
}

func TestWeComKFSyncEnterSessionAndImage(t *testing.T) {
	store := newMemKFSyncStore()
	client := &staticKFSyncClient{
		page: KFSyncPage{
			NextCursor: "cur_2",
			Messages: []KFSyncMessage{
				{
					MsgID:          "kf_ev_1",
					OpenKfID:       "wk_store_a",
					ExternalUserID: "wm_buyer_1",
					Origin:         WeComKFOriginSystem,
					MsgType:        "event",
					Event: KFSyncEventPayload{
						EventType:      "enter_session",
						OpenKfID:       "wk_store_a",
						ExternalUserID: "wm_buyer_1",
						Scene:          "miniprogram",
						SceneParam:     "uid=buyer-alice&order=ORD-10086",
						WelcomeCode:    "wc_999",
					},
				},
				{
					MsgID:          "kf_img_1",
					OpenKfID:       "wk_store_a",
					ExternalUserID: "wm_buyer_1",
					Origin:         WeComKFOriginCustomer,
					MsgType:        "image",
					Image:          KFSyncMediaPayload{MediaID: "media_broken_box_1"},
				},
			},
		},
	}

	svc := newSyncServiceWithStore(store, client)
	chPG := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	res, err := svc.Sync(t.Context(), chPG, ChannelConfig{OpenKfID: "wk_store_a"}, "tok", "")
	if err != nil {
		t.Fatalf("Sync failed: %v", err)
	}
	if res.SkippedEvents != 1 || len(res.EnterEvents) != 1 {
		t.Fatalf("expected 1 enter_session event and SkippedEvents=1, got %+v", res)
	}
	if res.EnterEvents[0].SceneParam != "uid=buyer-alice&order=ORD-10086" || res.EnterEvents[0].WelcomeCode != "wc_999" {
		t.Fatalf("unexpected enter_session event: %+v", res.EnterEvents[0])
	}
	if len(res.Messages) != 1 {
		t.Fatalf("expected 1 inbound image message, got %+v", res.Messages)
	}
	m := res.Messages[0]
	if m.MsgType != "image" || m.FileKey != "media_broken_box_1" || m.Text != "[图片]" || m.Extra["open_kfid"] != "wk_store_a" {
		t.Fatalf("unexpected image message: %+v", m)
	}
}

func TestIMManagerTriggerWeComKFSyncDeliversReply(t *testing.T) {
	var sentMu sync.Mutex
	var sentPayloads []map[string]any
	sentCh := make(chan struct{}, 2)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"kf_tok_123"}`))
		case "/cgi-bin/kf/send_msg":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			sentMu.Lock()
			sentPayloads = append(sentPayloads, body)
			sentMu.Unlock()
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			sentCh <- struct{}{}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	reg := NewRegistry(srv.Client())
	turnHandler := &fakeIMTurnHandler{}
	// Deliberately configure DedupStore(nil) to prove synced messages skip redundant dedup checks.
	mgr := NewIMManager(nil, reg, NewDedupStore(nil), nil, nil, turnHandler, nil)
	mgr.SetKFSyncClient(&staticKFSyncClient{
		page: KFSyncPage{
			NextCursor: "cur_done",
			Messages: []KFSyncMessage{
				{
					MsgID:          "kf_enter_1",
					OpenKfID:       "wk_store_live",
					ExternalUserID: "wm_u_42",
					Origin:         WeComKFOriginSystem,
					MsgType:        "event",
					Event: KFSyncEventPayload{
						EventType:      "enter_session",
						ExternalUserID: "wm_u_42",
						SceneParam:     "order=ORD-10086",
					},
				},
				{
					MsgID:          "kf_txt_1",
					OpenKfID:       "wk_store_live",
					ExternalUserID: "wm_u_42",
					Origin:         WeComKFOriginCustomer,
					MsgType:        "text",
					Text:           KFSyncTextPayload{Content: "帮我查一下订单"},
				},
			},
		},
	})
	mgr.setKFSyncStore(newMemKFSyncStore())

	if err := mgr.Start(t.Context()); err != nil {
		t.Fatalf("IMManager.Start failed: %v", err)
	}
	defer mgr.Stop()

	chID := uuid.New()
	wsID := uuid.New()
	cfg := ChannelConfig{
		CorpID:     "ww_corp",
		AppSecret:  "kf_sec",
		OpenKfID:   "wk_store_live",
		APIBaseURL: srv.URL,
	}
	ch := sqlc.Channel{
		ID:          pgtype.UUID{Bytes: chID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
		Kind:        TypeWeComKF,
		Name:        "测试微信客服",
		Status:      "active",
	}

	mgr.TriggerWeComKFSync(ch, cfg, "sync_tok", "wk_store_live")

	select {
	case <-sentCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for TriggerWeComKFSync reply delivery")
	}

	turnHandler.mu.Lock()
	if len(turnHandler.reqs) != 1 {
		turnHandler.mu.Unlock()
		t.Fatalf("expected 1 AI turn execution, got %d", len(turnHandler.reqs))
	}
	req := turnHandler.reqs[0]
	turnHandler.mu.Unlock()
	if req.Message.Extra["scene_param"] != "order=ORD-10086" {
		t.Fatalf("expected cached scene_param attached to message, got %+v", req.Message.Extra)
	}

	sentMu.Lock()
	defer sentMu.Unlock()
	if len(sentPayloads) != 1 || sentPayloads[0]["open_kfid"] != "wk_store_live" || sentPayloads[0]["touser"] != "wm_u_42" {
		t.Fatalf("unexpected kf/send_msg payload: %+v", sentPayloads)
	}
}

func TestWeComKFSendAutoClaimsNewSessionState0To1(t *testing.T) {
	t.Run("claims service_state 0 to 1 and retries send", func(t *testing.T) {
		var sendCalls, transCalls int
		var transState float64

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			switch r.URL.Path {
			case "/cgi-bin/gettoken":
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok_1"}`))
			case "/cgi-bin/kf/send_msg":
				sendCalls++
				if sendCalls == 1 {
					_, _ = w.Write([]byte(`{"errcode":95003,"errmsg":"send msg quota limit"}`))
					return
				}
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			case "/cgi-bin/kf/service_state/get":
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","service_state":0}`))
			case "/cgi-bin/kf/service_state/trans":
				transCalls++
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				transState, _ = body["service_state"].(float64)
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		adapter := NewWeComKFAdapter(srv.Client())
		cfg := ChannelConfig{CorpID: "ww_corp", AppSecret: "sec", OpenKfID: "wk_1", APIBaseURL: srv.URL}
		err := adapter.Send(t.Context(), cfg, OutboundMessage{ExternalUserID: "wm_new_1", Text: "您好"})
		if err != nil {
			t.Fatalf("expected auto-claim retry to succeed, got %v", err)
		}
		if sendCalls != 2 || transCalls != 1 || transState != 1 {
			t.Fatalf("expected sendCalls=2, transCalls=1, transState=1, got %d/%d/%.0f", sendCalls, transCalls, transState)
		}
	})

	t.Run("does not claim non-zero service_state", func(t *testing.T) {
		var transCalls int

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/cgi-bin/gettoken":
				_, _ = w.Write([]byte(`{"errcode":0,"access_token":"tok_1"}`))
			case "/cgi-bin/kf/send_msg":
				_, _ = w.Write([]byte(`{"errcode":95003,"errmsg":"send msg quota limit"}`))
			case "/cgi-bin/kf/service_state/get":
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","service_state":3}`))
			case "/cgi-bin/kf/service_state/trans":
				transCalls++
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		adapter := NewWeComKFAdapter(srv.Client())
		cfg := ChannelConfig{CorpID: "ww_corp", AppSecret: "sec", OpenKfID: "wk_1", APIBaseURL: srv.URL}
		err := adapter.Send(t.Context(), cfg, OutboundMessage{ExternalUserID: "wm_human_3", Text: "您好"})
		if err == nil || !strings.Contains(err.Error(), "95003") {
			t.Fatalf("expected 95003 error for service_state=3, got %v", err)
		}
		if transCalls != 0 {
			t.Fatalf("expected trans not called when service_state=3, got %d", transCalls)
		}
	})
}
