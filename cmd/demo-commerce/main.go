package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	democommerce "github.com/9Ashwin/vera/examples/demo-commerce"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("load config", "err", err)
		os.Exit(1)
	}

	dbURL := cmp.Or(os.Getenv("COMMERCE_DB_URL"), cfg.DatabaseURL())
	addr := cmp.Or(os.Getenv("COMMERCE_ADDR"), ":8090")
	hmacSecret := cmp.Or(os.Getenv("COMMERCE_HMAC_SECRET"), cfg.CommerceHMACSecret)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Error("connect postgres", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	srv, err := democommerce.NewServer(ctx, pool, hmacSecret)
	if err != nil {
		logger.Error("init demo-commerce", "err", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("demo-commerce listening", "addr", addr, "hmac_enabled", hmacSecret != "")
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("demo-commerce listen", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
