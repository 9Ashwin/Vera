package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	return r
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
