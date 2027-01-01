package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/channel"
	"github.com/9Ashwin/vera/internal/config"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/fault"
	"github.com/9Ashwin/vera/internal/modelcatalog"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RuntimeDeskHandler exposes Desk endpoints for curated model catalog observability
// and durable channel outbox inspection & dead-letter replay.
type RuntimeDeskHandler struct {
	cfg       config.Config
	router    *adkruntime.ResilientRouter
	outboxSvc *channel.OutboxService
	faults    *fault.Registry
}

// NewRuntimeDeskHandler constructs a RuntimeDeskHandler.
func NewRuntimeDeskHandler(cfg config.Config, router *adkruntime.ResilientRouter, outboxSvc *channel.OutboxService) *RuntimeDeskHandler {
	return &RuntimeDeskHandler{
		cfg:       cfg,
		router:    router,
		outboxSvc: outboxSvc,
	}
}

// SetFaultRegistry attaches the environment-gated fault drill registry.
func (h *RuntimeDeskHandler) SetFaultRegistry(reg *fault.Registry) {
	h.faults = reg
}

type faultSettingsResponse struct {
	fault.Settings
	Executions []fault.Execution `json:"executions"`
}

// GetFaultSettings returns the fault drill rules and recent execution audit entries.
func (h *RuntimeDeskHandler) GetFaultSettings(w http.ResponseWriter, _ *http.Request) {
	if h.faults == nil {
		writeJSON(w, http.StatusOK, faultSettingsResponse{Executions: []fault.Execution{}})
		return
	}
	writeJSON(w, http.StatusOK, faultSettingsResponse{
		Settings:   h.faults.Settings(),
		Executions: h.faults.ListExecutions("", 50),
	})
}

// UpdateFaultRule toggles a single fault rule in non-production environments.
func (h *RuntimeDeskHandler) UpdateFaultRule(w http.ResponseWriter, r *http.Request) {
	if h.faults == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("fault_unavailable", "fault registry is unavailable"))
		return
	}
	var req struct {
		Enabled *bool   `json:"enabled"`
		Target  *string `json:"target"`
		DelayMS *int    `json:"delay_ms"`
		TopK    *int    `json:"top_k"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
		return
	}
	update := fault.UpdateRuleRequest{Enabled: req.Enabled, Target: req.Target, TopK: req.TopK}
	if req.DelayMS != nil {
		d := time.Duration(*req.DelayMS) * time.Millisecond
		update.Delay = &d
	}
	rule, err := h.faults.UpdateRule(strings.TrimSpace(chi.URLParam(r, "faultType")), update)
	if err != nil {
		switch {
		case errors.Is(err, fault.ErrEnvironmentForbidden):
			apperror.WriteHTTP(w, apperror.Forbidden("fault_forbidden", err.Error()))
		case errors.Is(err, fault.ErrUnknownFaultType):
			apperror.WriteHTTP(w, apperror.BadRequest("unknown_fault_type", err.Error()))
		default:
			apperror.WriteHTTP(w, apperror.Internal("update fault rule", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// ResetFaultRule restores a fault rule to its disabled default state.
func (h *RuntimeDeskHandler) ResetFaultRule(w http.ResponseWriter, r *http.Request) {
	if h.faults == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("fault_unavailable", "fault registry is unavailable"))
		return
	}
	rule, err := h.faults.ResetRule(strings.TrimSpace(chi.URLParam(r, "faultType")))
	if err != nil {
		if errors.Is(err, fault.ErrUnknownFaultType) {
			apperror.WriteHTTP(w, apperror.BadRequest("unknown_fault_type", err.Error()))
		} else {
			apperror.WriteHTTP(w, apperror.Internal("reset fault rule", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

type faultScenariosResponse struct {
	Scenarios          []fault.ScenarioStatus `json:"scenarios"`
	Environment        string                 `json:"environment"`
	EnvironmentAllowed bool                   `json:"environment_allowed"`
}

// ListFaultScenarios returns preset drill scenarios with live state and assertion checks.
func (h *RuntimeDeskHandler) ListFaultScenarios(w http.ResponseWriter, _ *http.Request) {
	if h.faults == nil {
		writeJSON(w, http.StatusOK, faultScenariosResponse{Scenarios: []fault.ScenarioStatus{}})
		return
	}
	settings := h.faults.Settings()
	scenarios := h.faults.ListScenarios()
	if scenarios == nil {
		scenarios = []fault.ScenarioStatus{}
	}
	writeJSON(w, http.StatusOK, faultScenariosResponse{
		Scenarios:          scenarios,
		Environment:        settings.Environment,
		EnvironmentAllowed: settings.EnvironmentAllowed,
	})
}

// ApplyFaultScenario activates a preset drill scenario in non-production environments.
// An optional JSON body {"ttl_seconds": 900} overrides the default auto-recovery TTL.
func (h *RuntimeDeskHandler) ApplyFaultScenario(w http.ResponseWriter, r *http.Request) {
	if h.faults == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("fault_unavailable", "fault registry is unavailable"))
		return
	}
	var req struct {
		TTLSeconds *int `json:"ttl_seconds"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_json", "invalid request body"))
			return
		}
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	var (
		scenario fault.ScenarioStatus
		err      error
	)
	if req.TTLSeconds != nil {
		// Out-of-range values are forwarded as an invalid TTL so environment and
		// unknown-scenario errors keep precedence over TTL validation.
		seconds := *req.TTLSeconds
		if seconds < int(fault.ScenarioMinTTL/time.Second) || seconds > int(fault.ScenarioMaxTTL/time.Second) {
			seconds = 0
		}
		scenario, err = h.faults.ApplyScenarioWithTTL(id, time.Duration(seconds)*time.Second)
	} else {
		scenario, err = h.faults.ApplyScenario(id)
	}
	if err != nil {
		switch {
		case errors.Is(err, fault.ErrEnvironmentForbidden):
			apperror.WriteHTTP(w, apperror.Forbidden("fault_forbidden", err.Error()))
		case errors.Is(err, fault.ErrUnknownScenario):
			apperror.WriteHTTP(w, apperror.NotFound("unknown_scenario", err.Error()))
		case errors.Is(err, fault.ErrInvalidScenarioTTL):
			apperror.WriteHTTP(w, apperror.BadRequest("invalid_ttl", err.Error()))
		default:
			apperror.WriteHTTP(w, apperror.Internal("apply fault scenario", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, scenario)
}

// GetFaultScenarioReport returns the live or most recent finished drill report for a scenario.
func (h *RuntimeDeskHandler) GetFaultScenarioReport(w http.ResponseWriter, r *http.Request) {
	if h.faults == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("fault_unavailable", "fault registry is unavailable"))
		return
	}
	report, err := h.faults.GetScenarioReport(strings.TrimSpace(chi.URLParam(r, "id")))
	if err != nil {
		switch {
		case errors.Is(err, fault.ErrUnknownScenario):
			apperror.WriteHTTP(w, apperror.NotFound("unknown_scenario", err.Error()))
		default:
			apperror.WriteHTTP(w, apperror.Internal("get fault scenario report", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// ResetFaultScenario disables the scenario's rules and clears its active state.
func (h *RuntimeDeskHandler) ResetFaultScenario(w http.ResponseWriter, r *http.Request) {
	if h.faults == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("fault_unavailable", "fault registry is unavailable"))
		return
	}
	scenario, err := h.faults.ResetScenario(strings.TrimSpace(chi.URLParam(r, "id")))
	if err != nil {
		switch {
		case errors.Is(err, fault.ErrEnvironmentForbidden):
			apperror.WriteHTTP(w, apperror.Forbidden("fault_forbidden", err.Error()))
		case errors.Is(err, fault.ErrUnknownScenario):
			apperror.WriteHTTP(w, apperror.NotFound("unknown_scenario", err.Error()))
		default:
			apperror.WriteHTTP(w, apperror.Internal("reset fault scenario", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, scenario)
}

// GetModelCatalog returns the curated model catalog, active configured model slots,
// and live ResilientRouter circuit-breaker status.
func (h *RuntimeDeskHandler) GetModelCatalog(w http.ResponseWriter, _ *http.Request) {
	summary := modelcatalog.SummaryForConfig(
		h.cfg.LLMProvider,
		h.cfg.LLMPrimaryModel,
		h.cfg.LLMFastModel,
		h.cfg.LLMFallbackModel,
	)

	var routerStatus *adkruntime.RouterStatus
	if h.router != nil {
		snap := h.router.SnapshotStatus()
		routerStatus = &snap
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"active_provider": summary.ActiveProvider,
		"slots":           summary.Slots,
		"providers":       summary.Providers,
		"models":          summary.Models,
		"router_status":   routerStatus,
	})
}

// ListChannelOutbox returns durable channel outbox deliveries for the caller's workspace
// along with per-status counts.
func (h *RuntimeDeskHandler) ListChannelOutbox(w http.ResponseWriter, r *http.Request) {
	if h.outboxSvc == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items":  []sqlc.ChannelMessageOutbox{},
			"counts": map[string]int64{},
		})
		return
	}

	p, _ := auth.PrincipalFromContext(r.Context())
	wsPG := pgtype.UUID{Bytes: p.WorkspaceID, Valid: true}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit := int32(50)
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = int32(parsed)
		}
	}

	items, err := h.outboxSvc.ListByWorkspace(r.Context(), wsPG, status, limit)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("list channel outbox", err))
		return
	}
	if items == nil {
		items = []sqlc.ChannelMessageOutbox{}
	}

	counts, err := h.outboxSvc.StatsByWorkspace(r.Context(), wsPG)
	if err != nil {
		apperror.WriteHTTP(w, apperror.Internal("channel outbox stats", err))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"counts": counts,
	})
}

// RetryChannelOutbox resets a dead-lettered outbox row back to pending for immediate re-dispatch.
func (h *RuntimeDeskHandler) RetryChannelOutbox(w http.ResponseWriter, r *http.Request) {
	if h.outboxSvc == nil {
		apperror.WriteHTTP(w, apperror.BadRequest("outbox_unavailable", "channel outbox service is unavailable"))
		return
	}

	p, _ := auth.PrincipalFromContext(r.Context())
	outboxID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		apperror.WriteHTTP(w, apperror.BadRequest("invalid_id", "invalid outbox id"))
		return
	}

	row, err := h.outboxSvc.RetryDead(
		r.Context(),
		pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		pgtype.UUID{Bytes: outboxID, Valid: true},
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			apperror.WriteHTTP(w, apperror.NotFound("outbox_not_found", "dead-letter outbox entry not found"))
			return
		}
		apperror.WriteHTTP(w, apperror.Internal("retry channel outbox", err))
		return
	}

	writeJSON(w, http.StatusOK, row)
}
