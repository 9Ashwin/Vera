package boot

import (
	"context"
	"log/slog"
	"time"

	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/ledger"
)

func startBackgroundWorkers(
	logger *slog.Logger,
	queries *sqlc.Queries,
	authSvc *auth.Service,
	outboxSvc *channel.OutboxService,
	approvalSvc *ledger.ApprovalService,
) (stopOutbox context.CancelFunc, stopReaper context.CancelFunc) {
	outboxCtx, stopOutbox := context.WithCancel(context.Background())
	outboxSvc.StartWorker(outboxCtx, 2*time.Second)

	approvalSvc.StartSweeper(context.Background(), time.Minute)

	reaperCtx, stopReaper := context.WithCancel(context.Background())
	go func() {
		runPeriodicMaintenanceCleanup(reaperCtx, logger, queries, authSvc)
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-reaperCtx.Done():
				return
			case <-ticker.C:
				runPeriodicMaintenanceCleanup(reaperCtx, logger, queries, authSvc)
			}
		}
	}()
	return stopOutbox, stopReaper
}

func runPeriodicMaintenanceCleanup(
	ctx context.Context,
	logger *slog.Logger,
	queries *sqlc.Queries,
	authSvc *auth.Service,
) {
	if authSvc != nil {
		if n, err := authSvc.CleanupExpiredSandboxes(ctx); err == nil && n > 0 {
			logger.Info("cleaned up expired demo sandboxes", "count", n)
		}
	}
	if queries != nil {
		if n, err := queries.DeleteExpiredSemanticCache(ctx); err == nil && n > 0 {
			logger.Info("cleaned up expired semantic cache entries", "count", n)
		}
	}
}
