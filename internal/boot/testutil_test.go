package boot_test

import (
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/config"
)

// requireInfra checks that PostgreSQL and Redis are reachable before running full-stack integration tests.
// In local offline checkouts without Docker running, tests skip cleanly with an actionable hint;
// inside CI (CI != ""), missing infrastructure fails hard so regressions are never silently skipped.
func requireInfra(t *testing.T, cfg config.Config) {
	t.Helper()
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, err := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, err)
		}
		t.Skipf("PostgreSQL unavailable at %s (start local stack with 'make up' to run internal/boot integration tests): %v", pgAddr, err)
	} else {
		_ = conn.Close()
	}

	if cfg.RedisAddr != "" {
		if conn, err := net.DialTimeout("tcp", cfg.RedisAddr, 500*time.Millisecond); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("CI requires Redis at %s: %v", cfg.RedisAddr, err)
			}
			t.Skipf("Redis unavailable at %s (start local stack with 'make up' to run internal/boot integration tests): %v", cfg.RedisAddr, err)
		} else {
			_ = conn.Close()
		}
	}
}
