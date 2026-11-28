package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	samplecommerce "github.com/9Ashwin/vera/examples/sample-commerce"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/version"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	showVersion := flag.Bool("version", false, "print sample-commerce version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("sample-commerce", version.GetInfo())
		return
	}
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

	srv, err := samplecommerce.NewServer(ctx, pool, hmacSecret)
	if err != nil {
		logger.Error("init sample-commerce", "err", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("sample-commerce listening", "addr", addr, "hmac_enabled", hmacSecret != "", "version", version.GetInfo())
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("sample-commerce listen", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
