package adkruntime_test

import (
	"context"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/session/sessiontestsuite"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
)

var (
	migrateOnce sync.Once
	migrateErr  error
)

func openTestPGPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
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

	migrateOnce.Do(func() {
		migrateErr = internaldb.Migrate(cfg.DatabaseURL())
	})
	if migrateErr != nil {
		t.Fatalf("internaldb.Migrate: %v", migrateErr)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("vera-postgres (%s:%d) unreachable: %v", cfg.DBHost, cfg.DBPort, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func cleanupADKAppData(t *testing.T, pool *pgxpool.Pool, appName string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(ctx, `DELETE FROM adk_events WHERE app_name = $1`, appName)
		_, _ = pool.Exec(ctx, `DELETE FROM adk_sessions WHERE app_name = $1`, appName)
		_, _ = pool.Exec(ctx, `DELETE FROM adk_user_states WHERE app_name = $1`, appName)
		_, _ = pool.Exec(ctx, `DELETE FROM adk_app_states WHERE app_name = $1`, appName)
		_, _ = pool.Exec(ctx, `DELETE FROM adk_artifacts WHERE app_name = $1`, appName)
		_, _ = pool.Exec(ctx, `DELETE FROM adk_memories WHERE app_name = $1`, appName)
	})
}

func TestPGSessionService_ADKConformanceSuite(t *testing.T) {
	pool := openTestPGPool(t)
	suiteAppName := "vera_session_suite_" + uuid.NewString()[:8]

	sessiontestsuite.RunServiceTests(
		t,
		sessiontestsuite.SuiteOptions{
			SupportsUserProvidedSessionID: true,
			ProvidesServerAssignedEventID: false,
			ChecksRequestedAuthConfigs:    true,
			AppName:                       suiteAppName,
		},
		func(t *testing.T) session.Service {
			// Clean up before and after each subtest to ensure complete isolation across shared appName.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = pool.Exec(ctx, `DELETE FROM adk_events WHERE app_name = $1`, suiteAppName)
			_, _ = pool.Exec(ctx, `DELETE FROM adk_sessions WHERE app_name = $1`, suiteAppName)
			_, _ = pool.Exec(ctx, `DELETE FROM adk_user_states WHERE app_name = $1`, suiteAppName)
			_, _ = pool.Exec(ctx, `DELETE FROM adk_app_states WHERE app_name = $1`, suiteAppName)
			cleanupADKAppData(t, pool, suiteAppName)
			return adkruntime.NewPGSessionService(pool)
		},
	)
}

func TestPGSessionService_ListOrderingAndIdempotentDelete(t *testing.T) {
	pool := openTestPGPool(t)
	appName := "vera_sess_order_" + uuid.NewString()[:8]
	cleanupADKAppData(t, pool, appName)

	svc := adkruntime.NewPGSessionService(pool)
	ctx := t.Context()

	s1, err := svc.Create(ctx, &session.CreateRequest{AppName: appName, UserID: "u1", SessionID: "s-first"})
	if err != nil {
		t.Fatalf("Create s1: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	s2, err := svc.Create(ctx, &session.CreateRequest{AppName: appName, UserID: "u1", SessionID: "s-second"})
	if err != nil {
		t.Fatalf("Create s2: %v", err)
	}

	// Touch s1 with a newer event so s1 becomes the most recently updated session.
	time.Sleep(5 * time.Millisecond)
	if err := svc.AppendEvent(ctx, s1.Session, &session.Event{
		Author:       "user",
		InvocationID: "inv-bump",
		Timestamp:    time.Now().UTC(),
	}); err != nil {
		t.Fatalf("AppendEvent s1: %v", err)
	}

	listed, err := svc.List(ctx, &session.ListRequest{AppName: appName, UserID: "u1"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listed.Sessions) != 2 {
		t.Fatalf("List len = %d, want 2", len(listed.Sessions))
	}
	if listed.Sessions[0].ID() != s2.Session.ID() || listed.Sessions[1].ID() != s1.Session.ID() {
		t.Fatalf("List order = [%s, %s], want [%s, %s]",
			listed.Sessions[0].ID(), listed.Sessions[1].ID(), s2.Session.ID(), s1.Session.ID())
	}

	// Idempotent delete on missing session must succeed with nil error.
	if err := svc.Delete(ctx, &session.DeleteRequest{AppName: appName, UserID: "u1", SessionID: "never-existed"}); err != nil {
		t.Fatalf("Delete missing session error = %v, want nil", err)
	}
}
