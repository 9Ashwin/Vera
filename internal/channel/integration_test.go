package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testPGFixture struct {
	pool        *pgxpool.Pool
	queries     *sqlc.Queries
	workspaceID pgtype.UUID
}

func setupLivePG(t *testing.T) *testPGFixture {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, err := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, err)
		}
		t.Skipf("PostgreSQL unavailable at %s: %v", pgAddr, err)
	} else {
		_ = conn.Close()
	}

	dsn := cfg.DatabaseURL()
	if err := db.Migrate(dsn); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}

	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}

	queries := sqlc.New(pool)
	slug := "ch-test-" + uuid.NewString()[:8]
	ws, err := queries.UpsertWorkspace(t.Context(), sqlc.UpsertWorkspaceParams{
		Slug: slug,
		Name: "Channel Test Workspace " + slug,
	})
	if err != nil {
		pool.Close()
		t.Fatalf("create test workspace: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM workspaces WHERE id = $1", ws.ID)
		pool.Close()
	})

	return &testPGFixture{
		pool:        pool,
		queries:     queries,
		workspaceID: ws.ID,
	}
}

func (f *testPGFixture) createChannel(t *testing.T, kind, name string, cfg map[string]any) sqlc.Channel {
	t.Helper()
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal channel config: %v", err)
	}
	ch, err := f.queries.CreateChannel(t.Context(), sqlc.CreateChannelParams{
		WorkspaceID:   f.workspaceID,
		Kind:          kind,
		Name:          name,
		Status:        "active",
		Config:        rawCfg,
		WebhookSecret: "secret-123",
	})
	if err != nil {
		t.Fatalf("CreateChannel(%s): %v", kind, err)
	}
	return ch
}

type fakeKFSyncClient struct {
	mu      sync.Mutex
	pages   map[string]KFSyncPage
	cursors []string
}

func (c *fakeKFSyncClient) SyncMessages(_ context.Context, _ ChannelConfig, cursor, _, _ string) (KFSyncPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cursors = append(c.cursors, cursor)
	page, ok := c.pages[cursor]
	if !ok {
		return KFSyncPage{NextCursor: cursor, HasMore: false}, nil
	}
	return page, nil
}

func TestWeComKFSyncServiceLivePG(t *testing.T) {
	fx := setupLivePG(t)
	ch := fx.createChannel(t, TypeWeComKF, "企微客服测试", map[string]any{
		"open_kf_id": "wk_test_kf",
	})

	client := &fakeKFSyncClient{
		pages: map[string]KFSyncPage{
			"": {
				NextCursor: "cursor-page-1",
				HasMore:    true,
				Messages: []KFSyncMessage{
					{
						MsgID:          "kf-msg-1",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_1",
						SendTime:       1733280001,
						Origin:         WeComKFOriginCustomer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "你好，请问什么时候发货？"},
					},
					{
						MsgID:          "kf-echo-servicer",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_1",
						ServicerUserID: "servicer_alice",
						SendTime:       1733280002,
						Origin:         WeComKFOriginServicer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "客服回复回显，必须忽略"},
					},
					{
						MsgID:          "kf-sys-event",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_1",
						SendTime:       1733280003,
						Origin:         WeComKFOriginSystem,
						MsgType:        "event",
					},
				},
			},
			"cursor-page-1": {
				NextCursor: "cursor-page-2",
				HasMore:    false,
				Messages: []KFSyncMessage{
					// Re-delivered msgid from page 1 must be deduplicated cleanly.
					{
						MsgID:          "kf-msg-1",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_1",
						SendTime:       1733280001,
						Origin:         WeComKFOriginCustomer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "重复投递消息"},
					},
					{
						MsgID:          "kf-msg-2",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_2",
						SendTime:       1733280005,
						Origin:         WeComKFOriginCustomer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "帮我修改收货地址"},
					},
				},
			},
			"cursor-page-2": {
				NextCursor: "cursor-page-3",
				HasMore:    false,
				Messages: []KFSyncMessage{
					{
						MsgID:          "kf-msg-2",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_2",
						SendTime:       1733280005,
						Origin:         WeComKFOriginCustomer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "跨轮次重复投递"},
					},
					{
						MsgID:          "kf-msg-3",
						OpenKfID:       "wk_test_kf",
						ExternalUserID: "wm_buyer_3",
						SendTime:       1733280009,
						Origin:         WeComKFOriginCustomer,
						MsgType:        "text",
						Text:           KFSyncTextPayload{Content: "新的一轮消息"},
					},
				},
			},
		},
	}

	svc := NewSyncService(fx.queries, client, WithMaxSyncPages(10))
	cfg := ChannelConfig{OpenKfID: "wk_test_kf"}

	// First sync: pulls page 1 + page 2, persists cursor-page-2, filters echo/event, dedups kf-msg-1.
	res1, err := svc.Sync(t.Context(), ch.ID, cfg, "sync-tok-1", "")
	if err != nil {
		t.Fatalf("first Sync failed: %v", err)
	}
	if res1.PagesFetched != 2 || res1.LastCursor != "cursor-page-2" {
		t.Fatalf("unexpected sync1 pagination: %+v", res1)
	}
	if res1.SkippedEchoes != 1 || res1.SkippedEvents != 1 || res1.SkippedDupes != 1 {
		t.Fatalf("unexpected sync1 skip counts: %+v", res1)
	}
	if len(res1.Messages) != 2 || res1.Messages[0].ExternalEventID != "kf-msg-1" || res1.Messages[1].ExternalEventID != "kf-msg-2" {
		t.Fatalf("unexpected sync1 messages: %+v", res1.Messages)
	}

	// Verify cursor persisted in PostgreSQL.
	curRow, err := fx.queries.GetChannelSyncCursor(t.Context(), ch.ID)
	if err != nil {
		t.Fatalf("GetChannelSyncCursor failed: %v", err)
	}
	if curRow.CursorValue != "cursor-page-2" {
		t.Fatalf("persisted cursor = %q, want cursor-page-2", curRow.CursorValue)
	}

	// Second sync: must resume from cursor-page-2, skip re-delivered kf-msg-2, deliver kf-msg-3, advance to cursor-page-3.
	res2, err := svc.Sync(t.Context(), ch.ID, cfg, "sync-tok-2", "")
	if err != nil {
		t.Fatalf("second Sync failed: %v", err)
	}
	if res2.PagesFetched != 1 || res2.LastCursor != "cursor-page-3" || res2.SkippedDupes != 1 || len(res2.Messages) != 1 {
		t.Fatalf("unexpected sync2 result: %+v", res2)
	}
	if res2.Messages[0].ExternalEventID != "kf-msg-3" {
		t.Fatalf("expected kf-msg-3, got %+v", res2.Messages[0])
	}
}

func TestDedupStoreLivePG(t *testing.T) {
	fx := setupLivePG(t)
	ch := fx.createChannel(t, "webhook", "Dedup Test Channel", map[string]any{})
	store := NewDedupStore(fx.queries)

	// Empty event ID always returns isNew=true without inserting.
	for range 2 {
		isNew, err := store.CheckAndRecord(t.Context(), ch.ID, "")
		if err != nil || !isNew {
			t.Fatalf("CheckAndRecord empty event id = (%v, %v), want (true, nil)", isNew, err)
		}
	}

	isNew, err := store.CheckAndRecord(t.Context(), ch.ID, "evt-dedup-1")
	if err != nil || !isNew {
		t.Fatalf("first CheckAndRecord = (%v, %v), want (true, nil)", isNew, err)
	}
	isNew, err = store.CheckAndRecord(t.Context(), ch.ID, "evt-dedup-1")
	if err != nil || isNew {
		t.Fatalf("second CheckAndRecord = (%v, %v), want (false, nil)", isNew, err)
	}

	deleted, err := store.PruneBefore(t.Context(), time.Now().Add(time.Minute))
	if err != nil || deleted < 1 {
		t.Fatalf("PruneBefore = (%d, %v), want >= 1", deleted, err)
	}
}

type stubAdapter struct {
	typ    string
	sendFn func(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error
}

func (s *stubAdapter) Type() string { return s.typ }

func (s *stubAdapter) ParseWebhook(_ context.Context, _ ChannelConfig, _ http.Header, _ []byte) (ParseResult, error) {
	return ParseResult{}, nil
}

func (s *stubAdapter) Send(ctx context.Context, cfg ChannelConfig, msg OutboundMessage) error {
	return s.sendFn(ctx, cfg, msg)
}

type scopedChannelResolver struct {
	inner       ChannelResolver
	channelType string
}

func (r scopedChannelResolver) ResolveChannel(ctx context.Context, workspaceID, channelID pgtype.UUID) (ChannelConfig, string, error) {
	cfg, _, err := r.inner.ResolveChannel(ctx, workspaceID, channelID)
	if err != nil {
		return ChannelConfig{}, "", err
	}
	return cfg, r.channelType, nil
}

func TestOutboxServiceLivePG(t *testing.T) {
	t.Run("idempotent enqueue", func(t *testing.T) {
		fx := setupLivePG(t)
		chType := "webhook_test_" + uuid.NewString()[:8]
		ch := fx.createChannel(t, TypeWebhook, "Outbox Idem Channel", map[string]any{
			"webhook_url": "https://example.invalid/outbox",
		})
		resolver := scopedChannelResolver{
			inner:       NewQueriesChannelResolver(fx.queries),
			channelType: chType,
		}
		reg := NewRegistry(nil)
		svc := NewOutboxService(fx.queries, reg, resolver)

		payload, err := MarshalOutboundPayload(OutboundMessage{ExternalUserID: "u-idem", Text: "hello once"})
		if err != nil {
			t.Fatalf("MarshalOutboundPayload: %v", err)
		}
		in := EnqueueInput{
			WorkspaceID:    fx.workspaceID,
			ChannelID:      ch.ID,
			ChannelType:    chType,
			ExternalUserID: "u-idem",
			IdempotencyKey: "idem-key-" + uuid.NewString(),
			Payload:        payload,
		}
		first, created1, err := svc.Enqueue(t.Context(), in)
		if err != nil || !created1 {
			t.Fatalf("first Enqueue = (%v, %v, %v), want created=true", first.ID, created1, err)
		}
		second, created2, err := svc.Enqueue(t.Context(), in)
		if err != nil || created2 {
			t.Fatalf("second Enqueue = (%v, %v, %v), want created=false", second.ID, created2, err)
		}
		if first.ID != second.ID {
			t.Fatalf("idempotent enqueue returned different IDs: %v vs %v", first.ID, second.ID)
		}
	})

	t.Run("concurrent ProcessOnce SKIP LOCKED non-overlap", func(t *testing.T) {
		fxConc := setupLivePG(t)
		chType := "webhook_test_" + uuid.NewString()[:8]
		chConc := fxConc.createChannel(t, TypeWebhook, "Concurrent Channel", map[string]any{})
		resConc := scopedChannelResolver{
			inner:       NewQueriesChannelResolver(fxConc.queries),
			channelType: chType,
		}

		var (
			mu        sync.Mutex
			delivered = make(map[string]int)
		)
		reg := NewRegistry(nil)
		reg.Register(&stubAdapter{
			typ: chType,
			sendFn: func(_ context.Context, _ ChannelConfig, msg OutboundMessage) error {
				// Hold briefly so concurrent workers overlap while claiming rows.
				time.Sleep(25 * time.Millisecond)
				mu.Lock()
				delivered[msg.Text]++
				mu.Unlock()
				return nil
			},
		})
		svc := NewOutboxService(fxConc.queries, reg, resConc, WithLeaseDuration(30*time.Second))

		const totalItems = 12
		for i := range totalItems {
			payload, _ := MarshalOutboundPayload(OutboundMessage{
				ExternalUserID: fmt.Sprintf("user-%d", i),
				Text:           fmt.Sprintf("msg-%d", i),
			})
			if _, created, err := svc.Enqueue(t.Context(), EnqueueInput{
				WorkspaceID:    fxConc.workspaceID,
				ChannelID:      chConc.ID,
				ChannelType:    chType,
				ExternalUserID: fmt.Sprintf("user-%d", i),
				IdempotencyKey: fmt.Sprintf("conc-%s-%d", uuid.NewString()[:6], i),
				Payload:        payload,
			}); err != nil || !created {
				t.Fatalf("Enqueue %d failed: created=%v err=%v", i, created, err)
			}
		}

		var totalSent atomic.Int64
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for {
					st, err := svc.ProcessOnce(t.Context(), chType, 2)
					if err != nil {
						t.Errorf("ProcessOnce error: %v", err)
						return
					}
					totalSent.Add(int64(st.Sent))
					if st.Claimed == 0 {
						return
					}
				}
			})
		}
		wg.Wait()

		if totalSent.Load() != totalItems {
			t.Fatalf("totalSent = %d, want %d", totalSent.Load(), totalItems)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(delivered) != totalItems {
			t.Fatalf("delivered unique count = %d, want %d", len(delivered), totalItems)
		}
		for msg, count := range delivered {
			if count != 1 {
				t.Fatalf("message %q delivered %d times, want exactly 1 (SKIP LOCKED violation)", msg, count)
			}
		}
	})

	t.Run("exponential backoff to dead-letter then RetryDead and NonRetryableError immediate dead-letter", func(t *testing.T) {
		fxFlow := setupLivePG(t)
		chType := "webhook_test_" + uuid.NewString()[:8]
		chFlow := fxFlow.createChannel(t, TypeWebhook, "Retry & Dead-Letter Channel", map[string]any{})
		resFlow := scopedChannelResolver{
			inner:       NewQueriesChannelResolver(fxFlow.queries),
			channelType: chType,
		}

		var mode atomic.Int32 // 0 = retryable fail, 1 = non-retryable fail, 2 = succeed
		reg := NewRegistry(nil)
		reg.Register(&stubAdapter{
			typ: chType,
			sendFn: func(_ context.Context, _ ChannelConfig, msg OutboundMessage) error {
				switch mode.Load() {
				case 0:
					return errors.New("upstream 503 temporary unavailable")
				case 1:
					return NewNonRetryableError("invalid_webhook", http.StatusNotFound, errors.New("404 not found"))
				default:
					return nil
				}
			},
		})
		svc := NewOutboxService(
			fxFlow.queries,
			reg,
			resFlow,
			WithBackoff(30*time.Millisecond, 200*time.Millisecond),
			WithLeaseDuration(5*time.Second),
		)

		// 1. Retryable flow: max_attempts=2 -> reschedule -> dead -> RetryDead -> sent.
		p1, _ := MarshalOutboundPayload(OutboundMessage{ExternalUserID: "u-retry", Text: "retry-me"})
		rowRetry, created, err := svc.Enqueue(t.Context(), EnqueueInput{
			WorkspaceID:    fxFlow.workspaceID,
			ChannelID:      chFlow.ID,
			ChannelType:    chType,
			ExternalUserID: "u-retry",
			IdempotencyKey: "retry-flow-" + uuid.NewString(),
			Payload:        p1,
			MaxAttempts:    2,
		})
		if err != nil || !created {
			t.Fatalf("enqueue retry item failed: %v", err)
		}

		mode.Store(0)
		st1, err := svc.ProcessOnce(t.Context(), chType, 10)
		if err != nil || st1.Rescheduled != 1 || st1.Dead != 0 {
			t.Fatalf("attempt 1 stats = %+v, err=%v; want Rescheduled=1", st1, err)
		}

		// Wait for 30ms backoff window to elapse.
		time.Sleep(60 * time.Millisecond)

		st2, err := svc.ProcessOnce(t.Context(), chType, 10)
		if err != nil || st2.Dead != 1 {
			t.Fatalf("attempt 2 stats = %+v, err=%v; want Dead=1", st2, err)
		}

		// Enqueue a second item that fails immediately with NonRetryableError despite max_attempts=5.
		p2, _ := MarshalOutboundPayload(OutboundMessage{ExternalUserID: "u-perm", Text: "bad-target"})
		rowPerm, _, err := svc.Enqueue(t.Context(), EnqueueInput{
			WorkspaceID:    fxFlow.workspaceID,
			ChannelID:      chFlow.ID,
			ChannelType:    chType,
			ExternalUserID: "u-perm",
			IdempotencyKey: "perm-fail-" + uuid.NewString(),
			Payload:        p2,
			MaxAttempts:    5,
		})
		if err != nil {
			t.Fatalf("enqueue permanent fail item: %v", err)
		}
		mode.Store(1)
		stPerm, err := svc.ProcessOnce(t.Context(), chType, 10)
		if err != nil || stPerm.Dead != 1 || stPerm.Rescheduled != 0 {
			t.Fatalf("non-retryable stats = %+v, err=%v; want Dead=1 immediately", stPerm, err)
		}
		permRow, err := fxFlow.queries.GetChannelOutboxByID(t.Context(), sqlc.GetChannelOutboxByIDParams{
			ID:          rowPerm.ID,
			WorkspaceID: fxFlow.workspaceID,
		})
		if err != nil || permRow.Status != OutboxStatusDead || permRow.Attempts != 1 {
			t.Fatalf("expected immediate dead-letter at attempts=1, got status=%s attempts=%d err=%v", permRow.Status, permRow.Attempts, err)
		}

		// Verify workspace listing & counts before RetryDead: 2 dead rows.
		deadList, err := svc.ListByWorkspace(t.Context(), fxFlow.workspaceID, OutboxStatusDead, 10)
		if err != nil || len(deadList) != 2 {
			t.Fatalf("ListByWorkspace(dead) = (%d, %v), want 2", len(deadList), err)
		}
		countsBefore, err := svc.StatsByWorkspace(t.Context(), fxFlow.workspaceID)
		if err != nil || countsBefore[OutboxStatusDead] != 2 || countsBefore[OutboxStatusSent] != 0 {
			t.Fatalf("StatsByWorkspace before retry = %+v, err=%v", countsBefore, err)
		}

		// RetryDead on rowRetry -> switch adapter to succeed -> ProcessOnce -> sent!
		retried, err := svc.RetryDead(t.Context(), fxFlow.workspaceID, rowRetry.ID)
		if err != nil || retried.Status != OutboxStatusPending || retried.Attempts != 0 {
			t.Fatalf("RetryDead = (status=%s attempts=%d err=%v), want pending/0", retried.Status, retried.Attempts, err)
		}
		mode.Store(2)
		stSuccess, err := svc.ProcessOnce(t.Context(), chType, 10)
		if err != nil || stSuccess.Sent != 1 {
			t.Fatalf("post-RetryDead ProcessOnce = %+v, err=%v; want Sent=1", stSuccess, err)
		}

		countsAfter, err := svc.StatsByWorkspace(t.Context(), fxFlow.workspaceID)
		if err != nil || countsAfter[OutboxStatusSent] != 1 || countsAfter[OutboxStatusDead] != 1 {
			t.Fatalf("StatsByWorkspace after retry = %+v, err=%v; want sent=1 dead=1", countsAfter, err)
		}
	})

	t.Run("StartWorker background loop and graceful cancellation", func(t *testing.T) {
		fxWorker := setupLivePG(t)
		chType := "webhook_test_" + uuid.NewString()[:8]
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()

		chWorker := fxWorker.createChannel(t, TypeWebhook, "Worker Channel", map[string]any{
			"webhook_url": srv.URL,
		})
		reg := NewRegistry(srv.Client())
		svc := NewOutboxService(
			fxWorker.queries,
			reg,
			NewQueriesChannelResolver(fxWorker.queries),
			WithWorkerChannelType(chType),
		)

		payload, _ := MarshalOutboundPayload(OutboundMessage{ExternalUserID: "u-worker", Text: "deliver in background"})
		row, _, err := svc.Enqueue(t.Context(), EnqueueInput{
			WorkspaceID:    fxWorker.workspaceID,
			ChannelID:      chWorker.ID,
			ChannelType:    chType,
			ExternalUserID: "u-worker",
			IdempotencyKey: "worker-" + uuid.NewString(),
			Payload:        payload,
		})
		if err != nil {
			t.Fatalf("enqueue worker item: %v", err)
		}

		workerCtx, cancel := context.WithCancel(t.Context())
		svc.StartWorker(workerCtx, 20*time.Millisecond)

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			cur, err := fxWorker.queries.GetChannelOutboxByID(t.Context(), sqlc.GetChannelOutboxByIDParams{
				ID:          row.ID,
				WorkspaceID: fxWorker.workspaceID,
			})
			if err == nil && cur.Status == OutboxStatusSent {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}

		cancel()
		svc.Wait()

		finalRow, err := fxWorker.queries.GetChannelOutboxByID(t.Context(), sqlc.GetChannelOutboxByIDParams{
			ID:          row.ID,
			WorkspaceID: fxWorker.workspaceID,
		})
		if err != nil || finalRow.Status != OutboxStatusSent || !finalRow.SentAt.Valid {
			t.Fatalf("expected worker to deliver item, got status=%s sent_at_valid=%v err=%v", finalRow.Status, finalRow.SentAt.Valid, err)
		}
	})
}

func TestHTTPKFSyncClientAndOutboundEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"wecom-tok-1"}`))
		case "/cgi-bin/token":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"mp-tok-1"}`))
		case "/cgi-bin/kf/sync_msg":
			_, _ = w.Write([]byte(`{
				"errcode": 0,
				"next_cursor": "cur-http-1",
				"has_more": 0,
				"msg_list": [{
					"msgid": "http-kf-1",
					"open_kfid": "wk_1",
					"external_userid": "ext_u1",
					"send_time": 1733280500,
					"origin": 3,
					"msgtype": "text",
					"text": {"content": "HTTP sync hello"}
				}]
			}`))
		case "/cgi-bin/kf/send_msg":
			if !strings.Contains(r.URL.RawQuery, "access_token=wecom-tok-1") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case "/cgi-bin/message/custom/send":
			if !strings.Contains(r.URL.RawQuery, "access_token=mp-tok-1") {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	kfClient := NewHTTPKFSyncClient(srv.Client())
	page, err := kfClient.SyncMessages(t.Context(), ChannelConfig{
		CorpID:     "ww_corp",
		AppSecret:  "sec_1",
		OpenKfID:   "wk_1",
		APIBaseURL: srv.URL,
	}, "", "tok", "wk_1")
	if err != nil {
		t.Fatalf("HTTPKFSyncClient.SyncMessages failed: %v", err)
	}
	if page.NextCursor != "cur-http-1" || page.HasMore || len(page.Messages) != 1 || page.Messages[0].Text.Content != "HTTP sync hello" {
		t.Fatalf("unexpected sync page: %+v", page)
	}

	wecomKF := NewWeComKFAdapter(srv.Client())
	if err := wecomKF.Send(t.Context(), ChannelConfig{
		CorpID:     "ww_corp",
		AppSecret:  "sec_1",
		OpenKfID:   "wk_1",
		APIBaseURL: srv.URL,
	}, OutboundMessage{ExternalUserID: "ext_u1", Text: "您好，已为您处理"}); err != nil {
		t.Fatalf("WeComKFAdapter.Send failed: %v", err)
	}

	mp := NewWeChatMPAdapter(srv.Client())
	if err := mp.Send(t.Context(), ChannelConfig{
		AppID:      "wx_app",
		AppSecret:  "wx_sec",
		APIBaseURL: srv.URL,
	}, OutboundMessage{ExternalUserID: "oUser_1", Text: "公众号客服回复"}); err != nil {
		t.Fatalf("WeChatMPAdapter.Send failed: %v", err)
	}
}
