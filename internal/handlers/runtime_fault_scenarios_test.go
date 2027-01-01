package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/9Ashwin/vera/internal/fault"
	"github.com/go-chi/chi/v5"
)

func newFaultScenarioRouter(reg *fault.Registry) http.Handler {
	h := &RuntimeDeskHandler{}
	if reg != nil {
		h.SetFaultRegistry(reg)
	}
	r := chi.NewRouter()
	r.Get("/api/v1/desk/runtime/faults/scenarios", h.ListFaultScenarios)
	r.Post("/api/v1/desk/runtime/faults/scenarios/{id}/apply", h.ApplyFaultScenario)
	r.Post("/api/v1/desk/runtime/faults/scenarios/{id}/reset", h.ResetFaultScenario)
	r.Get("/api/v1/desk/runtime/faults/scenarios/{id}/report", h.GetFaultScenarioReport)
	return r
}

func doScenarioBodyRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func doScenarioRequest(t *testing.T, handler http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestFaultScenariosHandlerLifecycle(t *testing.T) {
	t.Parallel()

	reg := fault.NewRegistry("test", []string{"test"})
	router := newFaultScenarioRouter(reg)

	rec := doScenarioRequest(t, router, http.MethodGet, "/api/v1/desk/runtime/faults/scenarios")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}
	var list faultScenariosResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Scenarios) != 4 || !list.EnvironmentAllowed || list.Environment != "test" {
		t.Fatalf("unexpected list payload: %+v", list)
	}

	rec = doScenarioRequest(t, router, http.MethodPost, "/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply")
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var applied fault.ScenarioStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	if !applied.Active || applied.ID != "commerce_timeout_fallback" || applied.StartedAt == nil {
		t.Fatalf("unexpected apply payload: %+v", applied)
	}

	rec = doScenarioRequest(t, router, http.MethodPost, "/api/v1/desk/runtime/faults/scenarios/unknown_scenario/apply")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown apply status = %d, want 404", rec.Code)
	}

	rec = doScenarioRequest(t, router, http.MethodPost, "/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/reset")
	if rec.Code != http.StatusOK {
		t.Fatalf("reset status = %d, want 200", rec.Code)
	}
	var reset fault.ScenarioStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &reset); err != nil {
		t.Fatalf("decode reset: %v", err)
	}
	if reset.Active {
		t.Fatalf("reset scenario still active: %+v", reset)
	}
}

func TestFaultScenariosHandlerEnvironmentGate(t *testing.T) {
	t.Parallel()

	prod := newFaultScenarioRouter(fault.NewRegistry("production", []string{"test"}))
	rec := doScenarioRequest(t, prod, http.MethodPost, "/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("prod apply status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
	rec = doScenarioRequest(t, prod, http.MethodGet, "/api/v1/desk/runtime/faults/scenarios")
	if rec.Code != http.StatusOK {
		t.Fatalf("prod list status = %d, want 200", rec.Code)
	}
	var list faultScenariosResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if list.EnvironmentAllowed {
		t.Fatal("production list should report environment_allowed=false")
	}
}

func TestFaultScenariosHandlerUnavailableRegistry(t *testing.T) {
	t.Parallel()

	router := newFaultScenarioRouter(nil)
	rec := doScenarioRequest(t, router, http.MethodGet, "/api/v1/desk/runtime/faults/scenarios")
	if rec.Code != http.StatusOK {
		t.Fatalf("nil registry list status = %d, want 200", rec.Code)
	}
	rec = doScenarioRequest(t, router, http.MethodPost, "/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("nil registry apply status = %d, want 400", rec.Code)
	}
}

func TestFaultScenariosHandlerApplyTTLValidation(t *testing.T) {
	t.Parallel()

	reg := fault.NewRegistry("test", []string{"test"})
	router := newFaultScenarioRouter(reg)

	rec := doScenarioBodyRequest(t, router, http.MethodPost,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply", `{"ttl_seconds": 120}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply with ttl status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var applied fault.ScenarioStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatalf("decode apply: %v", err)
	}
	if applied.ExpiresAt == nil || applied.StartedAt == nil {
		t.Fatalf("apply with ttl missing timestamps: %+v", applied)
	}
	if got := applied.ExpiresAt.Sub(*applied.StartedAt); got.Seconds() != 120 {
		t.Fatalf("ttl = %v, want 120s", got)
	}

	for name, body := range map[string]string{
		"below min": `{"ttl_seconds": 29}`,
		"above max": `{"ttl_seconds": 3601}`,
		"zero":      `{"ttl_seconds": 0}`,
		"negative":  `{"ttl_seconds": -5}`,
	} {
		rec = doScenarioBodyRequest(t, router, http.MethodPost,
			"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s ttl status = %d, want 400, body=%s", name, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "invalid_ttl") {
			t.Fatalf("%s body = %s, want invalid_ttl", name, rec.Body.String())
		}
	}

	// Empty body and body without the ttl field fall back to the default TTL.
	for _, body := range []string{"", `{}`} {
		rec = doScenarioBodyRequest(t, router, http.MethodPost,
			"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("apply default body %q status = %d, want 200, body=%s", body, rec.Code, rec.Body.String())
		}
		var status fault.ScenarioStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
			t.Fatalf("decode default apply: %v", err)
		}
		if status.ExpiresAt == nil || status.StartedAt == nil {
			t.Fatalf("default apply missing timestamps: %+v", status)
		}
		if got := status.ExpiresAt.Sub(*status.StartedAt); got.Seconds() != 900 {
			t.Fatalf("default ttl = %v, want 900s", got)
		}
	}

	rec = doScenarioBodyRequest(t, router, http.MethodPost,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply", `{bad json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed body status = %d, want 400", rec.Code)
	}
}

func TestFaultScenariosHandlerReportLifecycle(t *testing.T) {
	t.Parallel()

	reg := fault.NewRegistry("test", []string{"test"})
	router := newFaultScenarioRouter(reg)

	// Idle report before any drill run.
	rec := doScenarioRequest(t, router, http.MethodGet,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/report")
	if rec.Code != http.StatusOK {
		t.Fatalf("idle report status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var idle fault.ScenarioReport
	if err := json.Unmarshal(rec.Body.Bytes(), &idle); err != nil {
		t.Fatalf("decode idle report: %v", err)
	}
	if idle.ScenarioID != "commerce_timeout_fallback" || idle.Conclusion != "idle" || idle.Passed {
		t.Fatalf("unexpected idle report: %+v", idle)
	}
	if len(idle.Assertions) != 1 || idle.Assertions[0].Passed || idle.Assertions[0].Required != 1 {
		t.Fatalf("idle assertions = %+v", idle.Assertions)
	}
	if idle.RuleCounts == nil || idle.RecentExecutions == nil || idle.GeneratedAt.IsZero() {
		t.Fatalf("idle report missing collections/generated_at: %+v", idle)
	}

	rec = doScenarioRequest(t, router, http.MethodPost,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/apply")
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if err := reg.ApplyCommerceFault(t.Context(), "get_order"); err == nil {
		t.Fatal("expected timeout fault to be injected")
	}

	rec = doScenarioRequest(t, router, http.MethodGet,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/report")
	if rec.Code != http.StatusOK {
		t.Fatalf("running report status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var running fault.ScenarioReport
	if err := json.Unmarshal(rec.Body.Bytes(), &running); err != nil {
		t.Fatalf("decode running report: %v", err)
	}
	if running.Conclusion != "passed" || !running.Passed || running.AffectedExecutions != 1 {
		t.Fatalf("unexpected running report: %+v", running)
	}
	if running.RuleCounts[fault.FaultCommerceTimeout] != 1 || len(running.RecentExecutions) != 1 {
		t.Fatalf("unexpected running report activity: %+v", running)
	}

	rec = doScenarioRequest(t, router, http.MethodGet,
		"/api/v1/desk/runtime/faults/scenarios/unknown_scenario/report")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown report status = %d, want 404, body=%s", rec.Code, rec.Body.String())
	}
}

func TestFaultScenariosHandlerReportUnavailableRegistry(t *testing.T) {
	t.Parallel()

	router := newFaultScenarioRouter(nil)
	rec := doScenarioRequest(t, router, http.MethodGet,
		"/api/v1/desk/runtime/faults/scenarios/commerce_timeout_fallback/report")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("nil registry report status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
}
