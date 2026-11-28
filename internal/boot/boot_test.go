package boot_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
)

func TestBootstrapHealthAndIdempotentMigrations(t *testing.T) {
	ctx := t.Context()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	requireInfra(t, cfg)

	// Run migrations twice to verify idempotency.
	if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	app, err := boot.New(ctx, cfg)
	if err != nil {
		t.Fatalf("boot.New: %v", err)
	}
	t.Cleanup(func() {
		_ = app.Close(t.Context())
	})

	// Verify ParadeDB pg_search and pgvector extensions are installed.
	var extCount int
	err = app.Pool.QueryRow(ctx,
		`SELECT count(*) FROM pg_extension WHERE extname IN ('pg_search', 'vector')`,
	).Scan(&extCount)
	if err != nil {
		t.Fatalf("query extensions: %v", err)
	}
	if extCount != 2 {
		t.Fatalf("expected 2 extensions (pg_search, vector), got %d", extCount)
	}

	// Verify sqlc PingDB works.
	okVal, err := app.Queries.PingDB(ctx)
	if err != nil || okVal != 1 {
		t.Fatalf("PingDB = (%d, %v), want (1, nil)", okVal, err)
	}

	ts := httptest.NewServer(app.Handler)
	t.Cleanup(ts.Close)

	// Verify /healthz.
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	// Verify /readyz against live PostgreSQL + Redis.
	readyResp, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	defer readyResp.Body.Close()
	if readyResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /readyz status = %d, want 200", readyResp.StatusCode)
	}

	var body struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.NewDecoder(readyResp.Body).Decode(&body); err != nil {
		t.Fatalf("decode /readyz: %v", err)
	}
	if body.Status != "ready" || body.Checks["postgres"] != "ok" || body.Checks["redis"] != "ok" {
		t.Fatalf("unexpected /readyz payload: %+v", body)
	}
}
