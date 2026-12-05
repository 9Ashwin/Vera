package handlers

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/realtime"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func TestStreamPubSub_ExitsCleanlyOnShutdown(t *testing.T) {
	t.Run("returns immediately when shutdownDone is already closed", func(t *testing.T) {
		broker := realtime.NewBroker(redis.NewClient(&redis.Options{Addr: "127.0.0.1:0"}))
		broker.Close()

		req := httptest.NewRequest(http.MethodGet, "/api/v1/desk/events", nil)
		rec := httptest.NewRecorder()

		done := make(chan struct{})
		go func() {
			defer close(done)
			streamPubSub(rec, req, nil, broker.Done())
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("streamPubSub did not exit immediately on closed shutdownDone")
		}
	})

	t.Run("active open SSE stream drains immediately during http.Server Shutdown", func(t *testing.T) {
		addr := os.Getenv("REDIS_ADDR")
		if addr == "" {
			addr = "127.0.0.1:6380"
		}
		rdb := redis.NewClient(&redis.Options{Addr: addr})
		defer rdb.Close()

		if err := rdb.Ping(context.Background()).Err(); err != nil {
			t.Skipf("redis unavailable at %s: %v", addr, err)
		}

		broker := realtime.NewBroker(rdb)
		convID := uuid.New()

		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sub := broker.SubscribeConversation(r.Context(), convID)
				defer sub.Close()
				streamPubSub(w, r, sub, broker.Done())
			}),
			ReadHeaderTimeout: 2 * time.Second,
		}
		srv.RegisterOnShutdown(func() {
			broker.Close()
		})

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		defer ln.Close()

		serveDone := make(chan error, 1)
		go func() {
			serveDone <- srv.Serve(ln)
		}()

		client := &http.Client{}
		resp, err := client.Get("http://" + ln.Addr().String() + "/events")
		if err != nil {
			t.Fatalf("SSE client GET failed: %v", err)
		}
		defer resp.Body.Close()

		reader := bufio.NewReader(resp.Body)
		firstLine, err := reader.ReadString('\n')
		if err != nil || !strings.Contains(firstLine, `"type":"CONNECTED"`) {
			t.Fatalf("expected CONNECTED SSE frame, got %q (err=%v)", firstLine, err)
		}

		// Shutdown with an open SSE client must unblock via broker.Close() far below timeout.
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Fatalf("http.Server.Shutdown failed with open SSE connection: %v", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("expected graceful shutdown in <1s, took %v", elapsed)
		}
	})
}
