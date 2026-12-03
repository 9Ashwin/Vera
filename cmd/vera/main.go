package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/version"
	"google.golang.org/adk/v2/cmd/launcher"
	"google.golang.org/adk/v2/cmd/launcher/console"
	"google.golang.org/adk/v2/cmd/launcher/universal"
	"google.golang.org/adk/v2/cmd/launcher/web"
	"google.golang.org/adk/v2/cmd/launcher/web/a2a"
	"google.golang.org/adk/v2/cmd/launcher/web/api"
	"google.golang.org/adk/v2/cmd/launcher/web/webui"
	"google.golang.org/adk/v2/exp/appinfo"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "adk" {
		runADKCLI(os.Args[2:])
		return
	}

	showVersion := flag.Bool("version", false, "print Vera version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("vera", version.GetInfo())
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}

	app, err := boot.New(ctx, cfg)
	if err != nil {
		slog.Error("bootstrap failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(shutdownCtx)
	}()

	srv := &http.Server{
		Addr:              cfg.AppAddr,
		Handler:           app.Handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("vera listening", "addr", cfg.AppAddr, "version", version.GetInfo())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutting down vera")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
	case err := <-errCh:
		if err != nil {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}
}

func runADKCLI(rawArgs []string) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config failed", "error", err)
		os.Exit(1)
	}

	app, err := boot.New(ctx, cfg)
	if err != nil {
		slog.Error("bootstrap failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(shutdownCtx)
	}()

	launcherCfg := &launcher.Config{
		AgentLoader:     app.ADKAppLoader,
		SessionService:  app.ADKSessionService,
		ArtifactService: app.ADKArtifactService,
		MemoryService:   app.ADKMemoryService,
		PluginConfig:    app.ADKPluginConfig,
	}

	hasFlag := func(name string) bool {
		for _, a := range rawArgs {
			if a == "-"+name || a == "--"+name ||
				strings.HasPrefix(a, "-"+name+"=") || strings.HasPrefix(a, "--"+name+"=") {
				return true
			}
		}
		return false
	}

	args := make([]string, 0, len(rawArgs)+2)
	for _, arg := range rawArgs {
		args = append(args, arg)
		// ADK web launcher's 15s default write timeout cuts off slow multi-step tool turns.
		if arg == "web" && !hasFlag("write-timeout") {
			args = append(args, "-write-timeout", "10m")
		}
	}

	l := universal.NewLauncher(
		console.NewLauncher(),
		web.NewLauncher(
			webui.NewLauncher(),
			a2a.NewLauncher(),
			appinfo.NewLauncher(),
			api.NewLauncher(),
		),
	)
	if err := l.Execute(ctx, launcherCfg, args); err != nil {
		slog.Error("vera adk launcher failed", "error", err)
		fmt.Fprintf(os.Stderr, "\n%s\n", l.CommandLineSyntax())
		os.Exit(1)
	}
}
