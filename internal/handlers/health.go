package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/9Ashwin/vera/internal/version"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// HealthHandler serves liveness and readiness probes.
type HealthHandler struct {
	pool  *pgxpool.Pool
	redis *redis.Client
}

func NewHealthHandler(pool *pgxpool.Pool, rdb *redis.Client) *HealthHandler {
	return &HealthHandler{pool: pool, redis: rdb}
}

func (h *HealthHandler) Healthz(w http.ResponseWriter, _ *http.Request) {
	v := version.Current()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"version":    v.Version,
		"commit":     v.Commit,
		"build_time": v.BuildTime,
	})
}

func (h *HealthHandler) Readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	pgStatus := "ok"
	redisStatus := "ok"
	statusCode := http.StatusOK

	if err := h.pool.Ping(ctx); err != nil {
		pgStatus = "error: " + err.Error()
		statusCode = http.StatusServiceUnavailable
	}
	if err := h.redis.Ping(ctx).Err(); err != nil {
		redisStatus = "error: " + err.Error()
		statusCode = http.StatusServiceUnavailable
	}

	writeJSON(w, statusCode, map[string]any{
		"status": func() string {
			if statusCode == http.StatusOK {
				return "ready"
			}
			return "degraded"
		}(),
		"checks": map[string]string{
			"postgres": pgStatus,
			"redis":    redisStatus,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
